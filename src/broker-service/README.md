# EasyTradeBrokerService

This service manages account balances and processes trades. It leverages gRPC to communicate with the `db-adapter` service for data persistence.

## Technologies used

- .NET 10 (ASP.NET Core)
- Docker
- gRPC

## Local build instructions

### Standard .NET Development

```bash
dotnet build
dotnet test test/BrokerService.test.csproj
dotnet run --project src/BrokerService.csproj
```
### Docker Build

From the repository root:

```bash
make build services=broker-service      # build the image from local source
make redeploy services=broker-service   # rebuild and recreate it in the running stack
```

`make` handles the build context and the shared `src/proto/` definitions for you. Run
`make help` for every target.

## Endpoints

See [`broker-service.http`](broker-service.http) for the full request collection - run it
straight from your editor. Plus `/version`, `/livez` and `/readyz`.

## Problem patterns

### Db not responding

When enabled, no new records will be added to Trade table, as they will fail. Problem pattern can be enabled using the api provided with the feature flag service.

### High CPU usage

When enabled every request will be delayed by **HIGH_CPU_USAGE_REQUEST_DELAY_MS** or default value if env var not set. During this time Collatz conjecture will be calculated for random numbers on to add a significant load to cpu. It will be run on **HIGH_CPU_USAGE_CONCURRENCY** tasks.

### Credit card validation

When enabled, the `cardNumber` field from deposit and withdraw request bodies is validated against the mainframe before the operation is processed. If the mainframe deems the card invalid, the request is rejected with a `400` response.

If the mainframe is unreachable, returns an error, or `MAINFRAME_SERVICE_ADDRESS` is not configured, the middleware fails open and the request proceeds normally. This means `MAINFRAME_SERVICE_ADDRESS` is only required when the flag is enabled.

The problem patterns are toggled through the feature flag service. The responses from the service are cached for **FEATURE_FLAG_CACHE_DURATION_S** or the default value if the env var is not set.

| Environment variable | Description |
| -------------------- | ----------- |
| `MAINFRAME_SERVICE_ADDRESS` | Base URL of the mainframe service (e.g. `https://<mainframe-host>:<port>`). Only required when the flag is enabled. |

## Fraud detection (direct)

One of the two fraud detection options in [fraud-detection/README.md](../../fraud-detection/README.md).
When enabled, every quick buy and sell is scored by a fraud detection model running on an
NVIDIA Triton Inference Server, using the IBM Z / LinuxONE on-chip AI accelerator. The score
(0 = normal, 1 = suspicious) is logged before the trade is placed:

```
🧠 Fraud score for BuyAssets: 0.6875
```

The score never blocks a trade. If Triton is unreachable or returns an error, the broker logs
a warning and the trade goes ahead without a score.

The model takes nine inputs: account, instrument, success, quantity, price, total value, hour
of day, day of week and direction. It was trained on account and instrument IDs from 1 to 9,
so each GUID is mapped to a stable number in that range.

| Environment variable | Description |
| -------------------- | ----------- |
| `ENABLE_FRAUD_DETECTION` | `true` to score trades. Off otherwise. |
| `TRITON_FRAUD_URL` | Triton inference URL, e.g. `http://svc-triton-accelerated:8000/v2/models/fraud_ensemble/infer`. |
| `FRAUD_PREPROCESSING` | `triton` (default): send raw features to `fraud_ensemble`, which scales them on the server. `broker`: scale them in the broker and call `fraud_model` directly (`.../v2/models/fraud_model/versions/1/infer`). |

## Trade events

The other fraud detection option: broker-service publishes one event to Kafka for every
quick buy and sell, after processing it. Failed attempts (for example, not enough money) are published too, marked
`succeeded: false`. [fraud-detection-service](../fraud-detection-service/README.md) reads
them and scores each trade for fraud; any other service can read them with its own consumer
group. The event schema is in that service's README.

Publishing happens in the background and never slows down or fails a trade. If Kafka is
unreachable, delivery is retried for 30 seconds and then a warning is logged. With
`KAFKA_BOOTSTRAP_SERVERS` unset, nothing is published.

The Kafka client, Confluent.Kafka, wraps the native librdkafka library, whose NuGet package
has no s390x build. The s390x image compiles librdkafka from source and puts it in the app
directory, where .NET finds it.

Each delivered event is logged:

```
📨 Published buy trade event 0b6f…-… to easytrade.trades [[1]] @42
```

| Environment variable | Description |
| -------------------- | ----------- |
| `KAFKA_BOOTSTRAP_SERVERS` | Kafka bootstrap address, e.g. `kafka.confluent.svc.cluster.local:9071`. Empty or unset turns publishing off. |
| `KAFKA_TRADES_TOPIC` | Topic to publish to. Default `easytrade.trades`. |
| `KAFKA_LINGER_MS` | How long to wait for more events before sending a batch, in milliseconds. Default `5`. `0` sends each event at once, for the lowest latency; a higher value means fewer, larger requests under heavy load. |
