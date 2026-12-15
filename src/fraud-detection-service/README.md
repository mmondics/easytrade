# Fraud detection service

Reads EasyTrade's trade events from Kafka, scores each trade with the fraud detection model
on an NVIDIA Triton Inference Server, and publishes the scores to another Kafka topic. It's
option B of [EasyTrade's fraud detection](../../fraud-detection/README.md); in option A,
broker-service calls Triton itself and this service isn't deployed.

```mermaid
flowchart LR
    broker[broker-service] -->|trade event| trades[(easytrade.trades)]
    trades --> fds[fraud-detection-service]
    fds -->|9 model inputs| triton[Triton: fraud_ensemble]
    triton -->|score| fds
    fds -->|score event| scores[(easytrade.fraud-scores)]
    trades -.-> other[any other consumer]
    scores -.-> other
```

The score is a number from 0 (looks normal) to 1 (looks suspicious). It is informational:
trades have already happened by the time they're scored, and nothing blocks on the result.

To deploy it on OpenShift with Triton and Confluent Platform, follow
[fraud-detection/README.md](../../fraud-detection/README.md).

## Topics

Both topics carry JSON, keyed by account ID, so each account's events stay in order on one
partition. Each message has a `schemaVersion`; a consumer should skip versions it doesn't
know.

### `easytrade.trades`

Published by [broker-service](../broker-service/README.md#trade-events): one event per quick
buy or sell, after the trade has been processed. Failed attempts (for example, not enough
money) are published too, with `succeeded: false`.

```json
{
  "schemaVersion": 1,
  "tradeId": "d0000000-0000-4000-8000-000000000009",
  "accountId": "b2e7414c-4475-44c6-a509-2b65d2ac8619",
  "instrumentId": "c0000000-0000-4000-8000-000000000001",
  "direction": "buy",
  "quantity": 2,
  "price": 149.99232,
  "succeeded": true,
  "failureReason": null,
  "timestamp": "2026-12-15T16:57:01+00:00"
}
```

| Field | Meaning |
| --- | --- |
| `tradeId` | The trade's ID, or `null` if the trade failed. |
| `direction` | `buy` or `sell`. |
| `quantity`, `price` | Shares and the price per share. |
| `succeeded` | Whether the trade went through. |
| `failureReason` | Exception name for a failed trade, such as `NotEnoughMoneyException`; otherwise `null`. |
| `timestamp` | When the trade was made (UTC). |

### `easytrade.fraud-scores`

Published by this service: one score per trade event.

```json
{
  "schemaVersion": 1,
  "tradeId": "d0000000-0000-4000-8000-000000000009",
  "accountId": "b2e7414c-4475-44c6-a509-2b65d2ac8619",
  "instrumentId": "c0000000-0000-4000-8000-000000000001",
  "direction": "buy",
  "succeeded": true,
  "score": 0.28076172,
  "model": "fraud_ensemble",
  "features": [7, 1, 1, 2, 149.99232, 299.98465, 16, 2, 1],
  "tradeTimestamp": "2026-12-15T16:57:01Z",
  "scoredAt": "2026-12-15T16:57:02.348Z"
}
```

`features` are the nine raw model inputs, in the order the model takes them: account,
instrument (each mapped from its GUID to a stable number from 1 to 9, the range the model
was trained on), succeeded, quantity, price, total value, hour of day and day of week (UTC,
Sunday = 0), and direction (1 = buy).

## Reading the topics from another service

Give each consuming service its **own consumer group**. Every group gets every message, so
a new service doesn't take events away from this one. From inside the cluster:

```bash
oc -n confluent exec kafka-0 -c kafka -- kafka-console-consumer \
  --bootstrap-server localhost:9071 --topic easytrade.fraud-scores \
  --group my-new-service --from-beginning --property print.key=true
```

From another pod, connect to `kafka.confluent.svc.cluster.local:9071` (Confluent for
Kubernetes' internal listener). The topics keep 7 days of messages
([`fraud-detection/kafka-topics.yaml`](../../fraud-detection/kafka-topics.yaml)).

## Configuration

| Variable | Default | Meaning |
| --- | --- | --- |
| `KAFKA_BOOTSTRAP_SERVERS` | (required) | Comma-separated Kafka bootstrap addresses. |
| `TRITON_FRAUD_URL` | (required) | Triton inference URL, e.g. `http://svc-triton-accelerated:8000/v2/models/fraud_ensemble/infer`. |
| `KAFKA_TRADES_TOPIC` | `easytrade.trades` | Topic to read trade events from. |
| `KAFKA_FRAUD_SCORES_TOPIC` | `easytrade.fraud-scores` | Topic to publish scores to. |
| `KAFKA_CONSUMER_GROUP` | `fraud-detection-service` | Consumer group. Replicas share the topic's partitions. |
| `KAFKA_START_OFFSET` | `latest` | Where a new consumer group starts: `latest` scores only new trades; `earliest` also scores what's already on the topic. |
| `FRAUD_PREPROCESSING` | `triton` | `triton` sends raw inputs to `fraud_ensemble`, which scales them. `service` scales them here and needs `TRITON_FRAUD_URL` pointed at `fraud_model` (`.../v2/models/fraud_model/versions/1/infer`). Both give the same score. |

## Behavior

- Offsets are committed after each event is handled, so a restart picks up where it left
  off. An event can be scored twice after a crash (at-least-once).
- A malformed event is logged and skipped.
- If Triton or Kafka is unavailable, an event is retried three times, one second apart,
  then logged and skipped, so an outage can't stall the topic.
- Each score is logged:

  ```json
  {"level":"info","msg":"🧠 Fraud score for buy trade","score":0.28076172,"tradeId":"d0000000-...","accountId":"b2e7414c-...","succeeded":true,"features":[7,1,1,2,149.99232,299.98465,16,2,1],"partition":0,"offset":12}
  ```

## Endpoints

The service has no HTTP API of its own. Like every EasyTrade service, it answers:

| Endpoint | Meaning |
| --- | --- |
| `GET /livez` | Always `200 OK` while the process runs. |
| `GET /readyz` | `200 OK` when a Kafka broker answers, otherwise `503`. |
| `GET /version` | Build version, date and commit. |

It isn't routed through the reverse proxy.

## Development

```bash
go test ./...
go build .
```

Locally, `compose.dev.yaml` runs it with a single-node Kafka under the `fraud-detection`
profile:

```bash
KAFKA_BOOTSTRAP_SERVERS=kafka:9092 \
TRITON_FRAUD_URL=http://<triton-host>:8000/v2/models/fraud_ensemble/infer \
  docker compose -f compose.dev.yaml --profile fraud-detection up -d
```

The service doesn't run Triton itself; Triton with the fraud model needs IBM Z or
LinuxONE for the AI accelerator.
