# Fraud dashboard

A live web page of EasyTrade's Kafka fraud detection pipeline, option B of
[EasyTrade's fraud detection](../../fraud-detection/README.md). It reads the trades topic
and the fraud scores topic, matches each trade to its score, and draws them as they
arrive.

![The fraud dashboard](../../images/fraud-dashboard.png)

```mermaid
flowchart LR
    broker[broker-service] -->|trade event| trades[(easytrade.trades)]
    trades --> fds[fraud-detection-service]
    fds <-->|score| triton[Triton]
    fds -->|score event| scores[(easytrade.fraud-scores)]
    trades --> dash[fraud-dashboard]
    scores --> dash
    dash -->|live updates| browser([browser])
```

It only reads Kafka. It doesn't call EasyTrade or Triton, and it writes nothing, so
turning it on or off changes nothing else.

## What the page shows

- **Where this data comes from:** the pipeline, with a live count of the messages read
  from each topic, and a short explanation.
- **Time range:** what the rest of the page covers, see below.
- **Summary:** trades and scores in the time range, how many were flagged, the average score,
  and the median time from a trade to its score.
- **Fraud score of each trade:** one dot per trade over time, with the flag threshold.
  Failed trades are hollow.
- **How scores are spread:** trades per score range, buys and sells.
- **Trades over time:** buys and sells, from the trades topic. The bars get finer as you
  zoom in, from one a minute over an hour to one a second over a minute.
- **Latest trades:** the newest 60 in the time range, with their scores. Hovering a row shows the topic,
  partition and offset of the messages it came from.

Each chart has a **Table** button that shows its numbers as a table. The page follows the
browser's light or dark setting.

### Changing the time range

The page starts by following all of its history. To look closer, for example at a load
test:

- **Follow a shorter window:** pick one of the buttons, such as **1m** or **5m**.
- **Zoom in:** drag across either time chart. **Zoom out**, or a double-click on the chart,
  doubles the range, and **Earlier** and **Later** move it by half its length.
- **Pick exact times:** fill in **From** and **To**, then **Apply**.
- **Hold still:** **Pause** freezes the current window.

A range you zoomed to, picked or paused stays put while newer trades arrive, and the page
keeps its trades even after they leave the history. **Resume** follows the newest
trades again. Reloading the page returns to all of the history.

## How it works

- **No consumer group.** It reads every partition of both topics directly, starting at
  the beginning of the history window (`DASHBOARD_HISTORY`, an hour by default). So every
  replica sees every message, it never takes messages from another consumer, and a
  restarted one rebuilds its page by reading the window again. It doesn't show up in
  `kafka-consumer-groups` or in Control Center's consumer groups.
- **Matching a trade to its score.** A score message repeats its trade's account,
  instrument, direction and timestamp, and the dashboard matches on those. That works for
  failed trades too, which have no `tradeId`. Either message can arrive first.
- **In memory only.** It keeps the trades of the window, at most 20,000, and forgets
  older ones.
- **Live updates.** The page opens one [server-sent
  events](https://developer.mozilla.org/en-US/docs/Web/API/Server-sent_events) stream
  (`/api/stream`): first the current trades, then each change as it arrives. A comment
  every 15 seconds keeps routers from closing an idle stream. A page that falls behind is
  disconnected, reconnects, and starts again from fresh data.
- **Self-contained page.** Styles, script and charts are all in one embedded file,
  with no outside libraries or fonts, so it works on clusters without internet access.

## Configuration

| Variable | Default | Meaning |
| --- | --- | --- |
| `KAFKA_BOOTSTRAP_SERVERS` | (required) | Comma-separated Kafka bootstrap addresses. |
| `KAFKA_TRADES_TOPIC` | `easytrade.trades` | Trades topic. |
| `KAFKA_FRAUD_SCORES_TOPIC` | `easytrade.fraud-scores` | Fraud scores topic. |
| `DASHBOARD_HISTORY` | `1h` | How far back the page shows and reads on start, from `1m` to `168h`. The topics keep 7 days. |
| `FLAG_THRESHOLD` | `0.7` | Trades scoring this or more are flagged. |

## Endpoints

| Endpoint | Meaning |
| --- | --- |
| `GET /` | The dashboard. |
| `GET /api/stream` | The page's live updates (server-sent events). |
| `GET /livez` | Always `200 OK` while the process runs. |
| `GET /readyz` | `200 OK` when a Kafka broker answers, otherwise `503`. |
| `GET /version` | Build version, date and commit. |

It isn't routed through EasyTrade's reverse proxy. On OpenShift,
`values-fraud-detection-kafka.yaml` gives it its own HTTPS route, `fraud-dashboard`
(`fraud-dashboard.route` in the values). Its address:

```bash
echo "https://$(oc -n easytrade get route fraud-dashboard -o jsonpath='{.spec.host}')"
```

## Development

```bash
go test ./...
go build .
```

Locally, `compose.dev.yaml` runs it with a single-node Kafka under the `fraud-detection`
profile, at <http://localhost:8099>:

```bash
docker compose -f compose.dev.yaml --profile fraud-detection up -d
```
