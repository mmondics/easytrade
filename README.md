# EasyTrade on IBM Z and LinuxONE

EasyTrade is a fake stock-trading web app built from a dozen small microservices. You can
log in, deposit money and buy and sell made-up stocks whose prices follow a 24-hour cycle.
[Dynatrace](https://github.com/Dynatrace/easytrade) built it as an observability demo.

This fork runs EasyTrade 2.0 on **Red Hat OpenShift on IBM Z and LinuxONE (s390x)**. It
also adds optional **real-time fraud detection**: every quick buy and sell is scored by a
neural network on the processor's on-chip AI accelerator, served by IBM Z Accelerated for
NVIDIA Triton Inference Server. Trades reach the model either directly from broker-service,
or through a Kafka pipeline, which also feeds a live dashboard and a long-term history
database from the same stream of trades.

| I want to… | Go to |
| --- | --- |
| Run EasyTrade on OpenShift on IBM Z / LinuxONE | [Quick start](#quick-start-openshift-on-ibm-z--linuxone), then [docs/openshift-s390x.md](docs/openshift-s390x.md) |
| Run it on a cluster with both s390x and x86 nodes | [Mixed-architecture clusters](docs/openshift-s390x.md#mixed-architecture-clusters) |
| Add fraud detection | [Fraud detection](#fraud-detection), then [fraud-detection/README.md](fraud-detection/README.md) |
| Use the trades for more than one thing with Kafka | [Kafka: one stream of trades, many uses](#kafka-one-stream-of-trades-many-uses) |
| Keep and query trade history | [fraud-detection/history/README.md](fraud-detection/history/README.md) |
| Build the s390x images myself | [docs/openshift-s390x.md, step 1](docs/openshift-s390x.md#1-build-the-images) |
| Understand the app itself | [About EasyTrade](#about-easytrade) |

## Quick start: OpenShift on IBM Z / LinuxONE

Ready-made s390x images for every service are on quay.io
(`quay.io/mmondics/easytrade-<service>:2.0-s390x`, except `2.0.3-s390x` for
`fraud-dashboard` and `2.0.1-s390x-fraud-kafka` for `broker-service`). The values file
[`helm/easytrade/values-openshift-s390x.yaml`](helm/easytrade/values-openshift-s390x.yaml)
points the Helm chart at them and switches the database to Postgres. You need `oc` and
`helm`, logged in to the cluster, and a clone of this repository.

```bash
# 1. Create a project. nginx, Postgres and the services run as the user their image
#    names, which OpenShift's default security policy doesn't allow. Don't do this in production.
oc new-project easytrade
oc adm policy add-scc-to-group anyuid system:serviceaccounts:easytrade

# 2. Install
helm install easytrade ./helm/easytrade -n easytrade \
  -f ./helm/easytrade/values-openshift-s390x.yaml

# 3. Print its address. The chart creates an HTTPS route for it.
oc -n easytrade get route easytrade -o jsonpath='{.spec.host}'
```

Open that address and log in as `james_norton` / `pass_james_123`. Give it a few minutes
after install. Until every service is up, some pages may show errors or no data.

By default the database has no persistent volume (the same as upstream), so trades and new
users are lost when the database pod restarts. The seed data comes back each time. To keep
it, see [Keep the database across restarts](#keep-the-database-across-restarts).

If your cluster has x86 compute nodes as well as s390x, add
`-f ./helm/easytrade/values-openshift-mixed-arch.yaml` after the s390x values file. That
keeps the database, db-adapter and broker-service on IBM Z and runs the web tier on x86. See
[Mixed-architecture clusters](docs/openshift-s390x.md#mixed-architecture-clusters).

[docs/openshift-s390x.md](docs/openshift-s390x.md) covers the details: what changed to make
each service build on s390x, building your own images, using the OpenShift internal
registry, and upgrading.

## Fraud detection

An optional step after installing EasyTrade. Each quick buy and sell gets a fraud score from
0 (looks normal) to 1 (looks suspicious). A small neural network computes it on the
processor's on-chip AI accelerator, served by Triton.

In the simplest setup, broker-service calls Triton directly before placing each trade and
logs the score. This needs only Triton:

```
broker-service ──▶ Triton (AI accelerator)          🧠 Fraud score for BuyAssets: 0.6875
```

The score is informational. Trading carries on as normal if Triton is down.

[fraud-detection/README.md](fraud-detection/README.md) has the setup steps. It also covers
Triton metrics in OpenShift monitoring, and how the model was trained and compiled for the
accelerator.

Calling the model directly means only broker-service ever sees the trade and its score. To
let other services use them too, send the trades through Kafka instead, as described next.

## Kafka: one stream of trades, many uses

This demo uses **Confluent Platform**, Confluent's enterprise distribution of Apache Kafka,
running on the same OpenShift cluster on IBM Z / LinuxONE.

With Kafka in the middle, broker-service publishes each trade once, to a **topic**, and
doesn't need to know who reads it. Kafka keeps the messages for 7 days, and every reader
gets all of them at its own pace. A new use for the data means adding a reader, not changing
the trading code.

![One stream of trades through Confluent Kafka: fraud-detection-service scores them with Triton, fraud-dashboard charts them live, and Kafka Connect stores them in PostgreSQL](images/kafka-streams.svg)

The same two topics serve three uses here:

| Use | What reads the topics | What you get |
| --- | --- | --- |
| **Fraud detection** | [fraud-detection-service](src/fraud-detection-service/README.md) | A score for every trade moments after it happens |
| **Live analytics** | [fraud-dashboard](src/fraud-dashboard/README.md) | A web page that charts trades and scores as they arrive |
| **Long-term retention and reporting** | [Kafka Connect](fraud-detection/history/README.md) | Every trade and score in PostgreSQL, kept past Kafka's 7 days and open to SQL |

### The bigger picture: a streamhouse

Many organizations run two separate data systems: a streaming one that reacts to events now,
and a warehouse or data lake, loaded in batches, that answers questions about the past. The
two need separate pipelines, and their answers can drift apart.

A **streamhouse** (short for *streaming lakehouse*) brings them together. Events are captured
once, as they happen, in a durable log that can be replayed. Real-time applications, analytics
and long-term storage are all fed from that log, so they all work from the same facts. IBM's
[streamhouse guide](https://www.ibm.com/think/topics/streamhouse-architecture-guide)
describes the architecture in full.

Kafka is the log at the center, and that's the part EasyTrade demonstrates: one trade, published
once, is scored for fraud, charted live and stored for later. It isn't a complete streamhouse.
A full one usually adds a stream processor such as Apache Flink, and keeps its history in open
table formats such as Apache Iceberg, which many query engines can share. Here,
fraud-detection-service does the processing and PostgreSQL holds the history, which is simpler
to run and enough for a demo. Because the topics are the shared starting point, you could add
those pieces later without changing EasyTrade.

### Fraud detection through Kafka

broker-service publishes each trade after processing it. fraud-detection-service reads the
trade, asks Triton for a score, and publishes the score to a second topic. Compared with
calling Triton directly:

- the score comes just after the trade instead of before it, so scoring never delays a trade,
- failed trades are scored too, such as an order the account can't pay for,
- any other service can use the trades and the scores.

You need Triton and Confluent Platform. (Other Kafka distributions should work too, with a
different address and topics you create yourself.) Follow
[fraud-detection/README.md](fraud-detection/README.md), using option B. Use this or the
direct setup, not both, or every trade is scored twice.

### Long-term history in PostgreSQL

Kafka Connect copies both topics into a PostgreSQL database of their own, using Confluent's
JDBC sink connector and no custom code. One query then shows each trade with its score,
however long ago it happened:

```sql
SELECT traded_at, direction, quantity, price, succeeded, score
FROM scored_trades
WHERE score >= 0.7
ORDER BY traded_at DESC;
```

If the database goes down, trading and scoring carry on. The messages wait in Kafka, and the
connectors catch up when it's back. Once fraud detection through Kafka is running, follow
[fraud-detection/history/README.md](fraud-detection/history/README.md) to add it.

This is separate from EasyTrade's own database, covered in the next section.

## Keep the database across restarts

[`values-postgres-persistence.yaml`](helm/easytrade/values-postgres-persistence.yaml) puts
Postgres' data on a 10 GiB PersistentVolume from the cluster's default storage class. To
use a different class or size, edit `storageClassName` and `size` in that file.

**On a new install,** add it after the s390x values file:

```bash
helm install easytrade ./helm/easytrade -n easytrade \
  -f ./helm/easytrade/values-openshift-s390x.yaml \
  -f ./helm/easytrade/values-postgres-persistence.yaml
```

**On an existing install,** Kubernetes won't add a volume to the database's StatefulSet in
place, so delete the StatefulSet first and let Helm recreate it. Whatever is in the database
now is lost; it would have been lost at the next restart anyway.

```bash
oc -n easytrade delete statefulset easytrade-db-postgres

helm upgrade easytrade ./helm/easytrade -n easytrade \
  -f ./helm/easytrade/values-openshift-s390x.yaml \
  -f ./helm/easytrade/values-postgres-persistence.yaml

oc -n easytrade rollout status statefulset/easytrade-db-postgres
```

Pass the same `-f` files and `--set` flags you used before, plus the new file. If you turned
on fraud detection, keep its values file (`values-fraud-detection-direct.yaml` or
`values-fraud-detection-kafka.yaml`) in the list, or the upgrade turns it off.

Afterwards:

- `oc -n easytrade get pvc` shows `data-easytrade-db-postgres-0` as `Bound`.
- The new database gets freshly seeded, and accounts get new IDs. Log out of EasyTrade and
  back in, or the browser keeps using the old account ID.
- db-adapter may restart once while the database is away. It reconnects on its own.

From then on the seed scripts run only the first time, so restarts keep your data. The
volume also survives `helm uninstall`. To start again from a clean database, delete it after
uninstalling: `oc -n easytrade delete pvc data-easytrade-db-postgres-0`.

The file runs Postgres as its own user (uid 70) and keeps the data in a subdirectory. Without
that, Postgres crashes on NFS storage with `chown: /var/lib/postgresql/data: Operation not
permitted`, because NFS usually won't let root change file ownership.

## How this fork differs from upstream

| Area | Change |
| --- | --- |
| Database | Postgres instead of MSSQL, which has no s390x image. |
| Images | Six services needed s390x-specific Dockerfile changes, mostly new base images. [docs/openshift-s390x.md](docs/openshift-s390x.md#what-differs-from-the-default-build) lists each one and why. |
| Build | [`scripts/build-s390x.sh`](scripts/build-s390x.sh) builds and pushes every image with podman on an s390x host. |
| Mixed architecture | [`values-openshift-mixed-arch.yaml`](helm/easytrade/values-openshift-mixed-arch.yaml) splits the services between s390x and x86 nodes. |
| Helm | [`values-openshift-s390x.yaml`](helm/easytrade/values-openshift-s390x.yaml) layers on top of the chart's defaults. It holds only what differs, so everything else in [`values.yaml`](helm/easytrade/values.yaml) still applies. |
| broker-service | Optional fraud scoring, either by calling Triton directly or by publishing trade events to Kafka ([broker-service README](src/broker-service/README.md#fraud-detection-direct)). Its s390x image compiles librdkafka, the native Kafka client, which has no s390x package new enough. |
| fraud-detection-service | New Go service for the Kafka option: scores trade events from Kafka with Triton and publishes the scores to Kafka ([README](src/fraud-detection-service/README.md)). |
| fraud-dashboard | New Go service for the Kafka option: a live web dashboard of the trades and their fraud scores, read from both topics ([README](src/fraud-dashboard/README.md)). |
| Trade history | For the Kafka option: Kafka Connect copies both topics into a separate PostgreSQL database ([README](fraud-detection/history/README.md)). |
| loadgen | Off by default. It drives a real browser, and Chromium isn't built for s390x; the image uses Firefox ESR instead but hasn't been tested on s390x. background-service still generates steady synthetic traffic. |
| offer-service | Fixes an upstream bug that returned HTTP 500 for an empty product filter. |

The rest of the code is upstream EasyTrade 2.0, so the upstream instructions below still
apply on x86 and ARM.

## About EasyTrade

### Architecture

All browser traffic enters through an nginx reverse proxy. State lives in one database, and
only `db-adapter` talks to it. Every other service reaches the data through `db-adapter`
over gRPC on port 50051, using the contracts in [`src/proto`](src/proto/ADAPTER_SERVICES.md).

The diagram is generated from `compose.dev.yaml` by `make update-graph`. Don't edit it by hand.

<!-- dependency-graph:start -->
```mermaid
flowchart TD
    background-service --> db-adapter
    background-service --> offer-service
    broker-service --> db-adapter
    broker-service --> feature-flag-service
    broker-service --> pricing-service
    broker-service --> user-service
    credit-card-order-service --> background-service
    credit-card-order-service --> db-adapter
    db-adapter --> db
    fraud-dashboard --> kafka
    fraud-detection-service --> kafka
    loadgen --> reverse-proxy
    offer-service --> db-adapter
    offer-service --> feature-flag-service
    offer-service --> user-service
    pricing-service --> db-adapter
    reverse-proxy --> background-service
    reverse-proxy --> broker-service
    reverse-proxy --> credit-card-order-service
    reverse-proxy --> feature-flag-service
    reverse-proxy --> frontend
    reverse-proxy --> offer-service
    reverse-proxy --> pricing-service
    user-service --> db-adapter
    background-service -.-> credit-card-order-service
    background-service -.-> feature-flag-service
    credit-card-order-service -.-> feature-flag-service

    class broker-service dotnet
    class background-service,db-adapter,feature-flag-service,fraud-dashboard,fraud-detection-service,pricing-service,user-service go
    class credit-card-order-service java
    class frontend,loadgen,offer-service node
    class db,kafka,reverse-proxy other

    classDef dotnet fill:#d2b4de,stroke:#6c3483,color:#1a1a1a,stroke-width:1px
    classDef go fill:#a9cce3,stroke:#1f618d,color:#1a1a1a,stroke-width:1px
    classDef java fill:#f8b4b4,stroke:#c0392b,color:#1a1a1a,stroke-width:1px
    classDef node fill:#a9dfbf,stroke:#1e8449,color:#1a1a1a,stroke-width:1px
    classDef other fill:#d5d8dc,stroke:#5d6d7e,color:#1a1a1a,stroke-width:1px

    subgraph Legend[Legend: implementation language]
        direction LR
        legend_dotnet["C# / .NET"]:::dotnet
        legend_go["Go"]:::go
        legend_java["Java"]:::java
        legend_node["TypeScript / Node.js"]:::node
        legend_other["Other / config (no language manifest)"]:::other
    end
```
<!-- dependency-graph:end -->
Solid arrows are `depends_on` links in compose. Dashed arrows are inferred from an
environment variable that names another service. Colors show each service's language.

### Services

| Service | Language | Path behind the proxy | What it does |
| --- | --- | --- | --- |
| [frontend](src/frontend/README.md) | TypeScript (React) | `/` | The web UI. |
| [reverse-proxy](src/reverse-proxy/README.md) | nginx | | Routes every request to the right service. |
| [broker-service](src/broker-service/README.md) | C# / .NET | `/broker-service` | Accounts, balances and trades: the core trading engine. Optionally scores trades with Triton, or publishes them to Kafka. |
| [fraud-detection-service](src/fraud-detection-service/README.md) | Go | | Scores trade events from Kafka for fraud with Triton, and publishes the scores to Kafka. Off unless configured. |
| [fraud-dashboard](src/fraud-dashboard/README.md) | Go | | Live web dashboard of the trades and their fraud scores, read from Kafka. Has its own route. Off unless configured. |
| [pricing-service](src/pricing-service/README.md) | Go | `/pricing-service` | Read-only instrument prices. |
| [user-service](src/user-service/README.md) | Go | `/user-service` | Login and sign-up. |
| [offer-service](src/offer-service/README.md) | TypeScript | `/offer-service` | Platforms and products offered to partner aggregators. |
| [credit-card-order-service](src/credit-card-order-service/README.md) | Java | `/credit-card-order-service` | Credit-card orders. |
| [feature-flag-service](src/feature-flag-service/README.md) | Go | `/feature-flag-service` | Feature flags, including the [problem patterns](#problem-patterns). |
| [background-service](src/background-service/README.md) | Go | `/background-service` | Synthetic traffic, price generation, the simulated card factory and courier, and (on Kubernetes) the problem-pattern controller. |
| [db-adapter](src/db-adapter/README.md) | Go | | The only service with a database connection; serves the others over gRPC. |
| db | Postgres (here) or MSSQL | | Schema and seed data in `src/db/postgres` and `src/db/mssql`. |
| [loadgen](src/loadgen/README.md) | TypeScript | | Browser-driven load generator. Off on s390x. |

Each service's README documents its endpoints. Every service also answers `/livez`,
`/readyz` and `/version`, and several ship a `.http` request collection you can run from
your editor. Most APIs speak JSON; credit-card-order-service, offer-service and
pricing-service also accept XML when you send an XML `Accept` or `Content-Type` header.

### Users

Log in as `james_norton` / `pass_james_123`. This account has history, and
background-service keeps adding trades to it. Or click **Sign up** to make your own. Sign-up
gives no confirmation and doesn't redirect, so go back to the login page and log in. New
accounts start with no money: deposit some before buying.

### Problem patterns

EasyTrade can misbehave on purpose so that monitoring tools have something to find. Four
problem patterns are switched on and off as feature flags:

| Pattern | Flag id | What happens |
| --- | --- | --- |
| DbNotResponding | `db_not_responding` | New trades fail with a database error. About 20 minutes of this should raise a problem in Dynatrace. |
| ErgoAggregatorSlowdown | `ergo_aggregator_slowdown` | Two partner aggregators get slow responses from offer-service and stop calling it for a while: a short slowdown, then about 40% less traffic on some requests. |
| FactoryCrisis | `factory_crisis` | The simulated factory stops making cards, so credit-card orders stall. |
| HighCpuUsage | `high_cpu_usage` | broker-service slows down and burns CPU. On Kubernetes, background-service also puts a CPU limit on broker-service, so the pod gets throttled. |

Turn one on or off through the reverse proxy (use your route's host on OpenShift):

```bash
curl -X PUT "http://<host>/feature-flag-service/v1/flags/<flag id>" \
  -H "accept: application/json" -d '{"enabled": true}'
```

Leave off the trailing slash: the router redirects `/v1/flags/<id>/`, and the redirect drops
the request body, so nothing changes. You can also toggle patterns from the frontend.
`GET /feature-flag-service/v1/flags` lists all eight flags; the other four control the
frontend's flag page and credit-card faults. See the
[feature-flag-service README](src/feature-flag-service/README.md).

## Other ways to run it (upstream)

These are upstream EasyTrade's options. They pull or build x86/ARM images, not the s390x
ones.

### Docker Compose

With Docker 20.10.13 or later and the Compose v2 plugin:

```bash
docker compose up -d      # pre-built images from Dynatrace's registry
```

Open `http://localhost`. To build from local source instead, use the root
[`Makefile`](Makefile): `make start` builds and starts everything, `make redeploy
services=<name>` rebuilds one service after a code change, `make stop` stops the stack, and
`make help` lists the rest. Upstream defaults to MSSQL; to use Postgres, swap which
`DB_TYPE` / `DB_URL` pair is commented out in [`.env`](.env).

The dev stack (`compose.dev.yaml`) also publishes each service on its own host port, so you
can call one directly without nginx. `compose.dev.yaml` lists them.

### Kubernetes

```bash
helm install easytrade oci://europe-docker.pkg.dev/dynatrace-demoability/helm/easytrade \
  --create-namespace --namespace easytrade
```

Or `make k8s-install` to install the chart in this repository with its default (x86/ARM,
MSSQL) values.

## Monitoring with Dynatrace

EasyTrade was built to show off Dynatrace, including business events. These parts of the
repository are upstream's and work unchanged:

- [`monaco/`](monaco) holds the Dynatrace configuration, applied with
  [Monaco](https://github.com/Dynatrace/dynatrace-configuration-as-code). See its
  [README](monaco/README.md), and Dynatrace's
  [business event capture](https://www.dynatrace.com/support/help/platform-modules/business-analytics/ba-events-capturing)
  docs.
- `.vscode/` configures the [Dynatrace MCP server](https://github.com/dynatrace-oss/dynatrace-mcp)
  for GitHub Copilot in VS Code.

Upstream's GitHub Actions workflows, which build and release to Dynatrace's own registries,
aren't included: this fork's images are built with
[`scripts/build-s390x.sh`](scripts/build-s390x.sh).

## Credits

EasyTrade is by [Dynatrace](https://github.com/Dynatrace/easytrade). This fork adds the
s390x port, fraud detection and the Kafka pipeline.
