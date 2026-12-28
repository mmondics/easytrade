# Trade history: from Kafka to PostgreSQL

Kafka keeps EasyTrade's trade and fraud score events for 7 days. This directory copies both
topics into a PostgreSQL database as they arrive, so you can keep them for as long as you
like and query them with SQL. There's no custom code: Kafka Connect does the copying with
Confluent's JDBC sink connector.

```mermaid
flowchart LR
    trades[(Kafka<br/>easytrade.trades)] --> c1[trades-to-history]
    scores[(Kafka<br/>easytrade.fraud-scores)] --> c2[fraud-scores-to-history]
    subgraph connect[Kafka Connect]
        c1
        c2
    end
    c1 --> t1
    c2 --> t2
    subgraph db[PostgreSQL: history]
        t1[trade_events] --> v[scored_trades]
        t2[fraud_scores] --> v
    end
```

The history database is separate from EasyTrade's own database. Reports on it don't slow
down trading, and it keeps its data when EasyTrade is reinstalled.

| File | What it creates |
| --- | --- |
| [`postgres.yaml`](postgres.yaml) | PostgreSQL 18 with a 10 GiB volume, its tables and its service, in the `easytrade-history` project |
| [`connect.yaml`](connect.yaml) | A Kafka Connect worker with the JDBC connector, in the `confluent` project |
| [`connectors.yaml`](connectors.yaml) | The two connectors, one per topic |
| [`controlcenter-connect.yaml`](controlcenter-connect.yaml) | Nothing new: a patch that lists the Connect cluster in Control Center |

## Before you start

You need:

- The Kafka pipeline running: [step 2B of the fraud detection guide](../README.md#2b-turn-on-the-kafka-pipeline).
- Confluent Platform 8.2 or later, deployed by Confluent for Kubernetes in the `confluent`
  project. The connectors use a setting (`schema.content`) that arrived in Kafka 4.2. This
  was tested with 8.4.1.
- A cluster that can pull from `registry.redhat.io` and `cp.icr.io`. OpenShift normally has
  credentials for the first. The second needs an IBM entitlement key in the cluster's pull
  secret. To use Confluent's own images instead, change `image` in `connect.yaml`.
- Internet access from the `confluent` project: the Connect pod downloads the JDBC connector
  from Confluent Hub when it starts.
- A default storage class.

## Set it up

Run these from the repository root.

**1. Create the project and the database login.** The password is generated and stored in
two secrets: one for PostgreSQL, and one that Kafka Connect reads.

```bash
oc new-project easytrade-history

PW=$(openssl rand -hex 24)
oc -n easytrade-history create secret generic history-db-user \
  --type=kubernetes.io/basic-auth \
  --from-literal=username=history --from-literal=password="$PW"
printf 'username=history\npassword=%s\n' "$PW" | oc -n confluent create secret generic \
  history-db-credentials --from-file=history-db.properties=/dev/stdin
unset PW
```

**2. Start PostgreSQL.** It creates its tables when it starts.

```bash
oc apply -f fraud-detection/history/postgres.yaml
oc -n easytrade-history rollout status statefulset/history-db
```

**3. Start Kafka Connect.** Wait until `STATUS` is `RUNNING`; it takes a minute or two.

```bash
oc apply -f fraud-detection/history/connect.yaml
oc -n confluent get connect -w
```

**4. Start the connectors.** They begin with the oldest message Kafka still has, so trades
made in the last 7 days are copied too.

```bash
oc apply -f fraud-detection/history/connectors.yaml
oc -n confluent get connector
```

Both should show `RUNNING` and `3/3` tasks ready.

**5. Show them in Control Center.** It only lists the Connect clusters named in its own
settings, so add this one. Skip this step if you don't use Control Center.

```bash
oc -n confluent patch controlcenter controlcenter --type merge \
  --patch-file fraud-detection/history/controlcenter-connect.yaml
```

Control Center restarts, which takes a few minutes; Kafka and the connectors keep running.
The cluster then appears under **Connect**. The patch replaces Control Center's whole list of
Connect clusters, so if it already has others, add them to the file first.

## Query the history

Open a SQL prompt:

```bash
oc -n easytrade-history exec -it history-db-0 -- psql -d history
```

`scored_trades` is the place to start. It has one row per trade, with its score, or an empty
score if it was never scored. The latest trades:

```sql
SELECT traded_at, direction, quantity, price, succeeded, score
FROM scored_trades
ORDER BY traded_at DESC
LIMIT 20;
```

Trades and suspicious trades per day, using the dashboard's threshold of 0.7:

```sql
SELECT date_trunc('day', traded_at) AS day,
       count(*) AS trades,
       count(*) FILTER (WHERE score >= 0.7) AS suspicious,
       round(sum(quantity * price) FILTER (WHERE succeeded), 2) AS value_traded
FROM scored_trades
GROUP BY day
ORDER BY day;
```

Accounts with the most suspicious trades:

```sql
SELECT account_id, count(*) AS suspicious, max(score) AS highest
FROM scored_trades
WHERE score >= 0.7
GROUP BY account_id
ORDER BY suspicious DESC
LIMIT 10;
```

| Table or view | Holds |
| --- | --- |
| `trade_events` | Every message from `easytrade.trades`, including failed trades and why they failed |
| `fraud_scores` | Every message from `easytrade.fraud-scores`, including the 9 numbers the model was given |
| `scored_trades` | The two joined on account, instrument, direction and time |

## How it behaves

- **No duplicates.** Kafka Connect can deliver a message twice. Each row's key is the
  message's topic, partition and offset, so a repeat overwrites the same row.
- **If the database is down,** trading and scoring carry on, and messages wait in Kafka. The
  connectors retry, then catch up once it's back. After a long outage, check them with
  `oc -n confluent get connector`. An outage longer than 7 days loses the oldest messages,
  because Kafka deletes them.
- **The topics hold plain JSON with no schema,** which the JDBC connector can't use on its
  own. `connectors.yaml` supplies the schema, so the services that publish the messages
  didn't have to change.
- **A new message field isn't stored automatically.** Add it to the table in `postgres.yaml`,
  and to the schema and `renames` in `connectors.yaml`. For an existing table, also run
  `ALTER TABLE ... ADD COLUMN`.

This is a demo setup: one PostgreSQL instance, on one volume, with no backups. For history
you can't afford to lose, add backups to storage outside the cluster.

## Remove it

If you did step 5, first take the Connect cluster off Control Center's list. This clears the
whole list, so if it has other clusters, edit the resource instead.

```bash
oc -n confluent patch controlcenter controlcenter --type merge \
  -p '{"spec":{"dependencies":{"connect":null}}}'
```

Then delete everything:

```bash
oc delete -f fraud-detection/history/connectors.yaml
oc delete -f fraud-detection/history/connect.yaml
oc -n confluent delete secret history-db-credentials
oc delete project easytrade-history   # deletes the history too
```

EasyTrade and the fraud detection pipeline carry on without it.
