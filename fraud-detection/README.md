# Fraud detection on the IBM Z / LinuxONE AI accelerator

This directory adds real-time fraud scoring to EasyTrade. Each quick buy or sell is scored
by a small neural network on **IBM Z Accelerated for NVIDIA Triton Inference Server**,
which runs the model on the on-chip AI accelerator (NNPA) of IBM z16 / z17 and
LinuxONE 4 / 5. The score is between 0 (looks normal) and 1 (looks suspicious).

It's an optional step after installing EasyTrade, and there are two ways to connect
trading to the model:

| | **Option A: direct** | **Option B: Kafka pipeline** |
| --- | --- | --- |
| Path | broker-service calls Triton for each trade | broker-service publishes each trade to Kafka; fraud-detection-service reads it, calls Triton, and publishes the score to Kafka |
| Needs | Triton | Triton and Kafka (for example Confluent Platform) |
| When the score is made | Before the trade is placed | Just after the trade, asynchronously |
| Where the score goes | broker-service log | fraud-detection-service log, the `easytrade.fraud-scores` topic, and a live dashboard |
| Other services can use the data | No | Yes: any service can read the trades and scores topics |
| Long-term history | No | Optional: [copy both topics to PostgreSQL](history/README.md) |
| Failed trades scored | No | Yes, with `succeeded = 0` |

In both, the score is informational. It never blocks a trade, and if Triton (or Kafka) is
down, trading goes on as normal. Pick one; with both on, every trade is scored twice.

- [How it works](#how-it-works)
- [Before you start](#before-you-start)
- [1. Deploy Triton and the model](#1-deploy-triton-and-the-model)
- [2A. Turn on direct scoring](#2a-turn-on-direct-scoring)
- [2B. Turn on the Kafka pipeline](#2b-turn-on-the-kafka-pipeline)
- [3. See it work](#3-see-it-work)
- [Switching options or turning it off](#switching-options-or-turning-it-off)
- [Optional: keep a long-term history in PostgreSQL](#optional-keep-a-long-term-history-in-postgresql)
- [Optional: send test trades from your workstation](#optional-send-test-trades-from-your-workstation)
- [Optional: Triton metrics in OpenShift monitoring](#optional-triton-metrics-in-openshift-monitoring)
- [Reference: the model](#reference-the-model)

## How it works

**Option A, direct:**

```mermaid
flowchart LR
    user([User]) -->|quick buy / sell| broker[broker-service]
    broker -->|9 raw features<br/>HTTP, KServe v2| triton[Triton: fraud_ensemble]
    triton -->|score 0..1| broker
    broker -->|logs score, places trade| db-adapter
```

**Option B, Kafka pipeline:**

```mermaid
flowchart LR
    user([User]) -->|quick buy / sell| broker[broker-service]
    broker -->|places trade| db-adapter
    broker -->|trade event| trades[(Kafka<br/>easytrade.trades)]
    trades --> fds[fraud-detection-service]
    fds -->|9 raw features<br/>HTTP, KServe v2| triton[Triton: fraud_ensemble]
    triton -->|score 0..1| fds
    fds -->|score event| scores[(Kafka<br/>easytrade.fraud-scores)]
    trades --> dash[fraud-dashboard]
    scores --> dash
    trades -.-> other[other consumers]
    scores -.-> other
```

### The Kafka pipeline (option B)

Kafka only stores messages until a client reads them; it doesn't send them anywhere. Triton
only answers HTTP or gRPC requests. So option B needs a program in between that reads each
trade and asks Triton for a score. That program is
[fraud-detection-service](../src/fraud-detection-service/README.md), a small Go service
with no web pages and no database. For each trade it:

1. reads the trade event from `easytrade.trades`,
2. turns it into the 9 numbers the model expects (see the feature table below),
3. calls Triton's `fraud_ensemble` model, the same one option A uses,
4. publishes the trade and its score to `easytrade.fraud-scores`, and logs it.

broker-service only publishes the trade and carries on, so a slow or stopped Triton never
holds up trading. If Triton fails, fraud-detection-service tries 3 times, then logs the
error and moves on to the next trade. It skips messages it can't read.

The two topics:

| Topic | Written by | Each message holds |
| --- | --- | --- |
| `easytrade.trades` | broker-service | One quick buy or sell, including failed ones: account, instrument, direction, quantity, price, whether it succeeded (and why not), and the time. |
| `easytrade.fraud-scores` | fraud-detection-service | The trade's account, instrument, direction and outcome, plus its score, the model that made it, the 9 features sent, and when it was traded and scored. |

Messages on both are JSON, with the account ID as the key, so each account's trades stay
in order. Both carry a `schemaVersion`. Failed trades have no `tradeId`. The service's
[README](../src/fraud-detection-service/README.md#topics) has the full schemas and
examples.

**The dashboard.** [fraud-dashboard](../src/fraud-dashboard/README.md) is a live web page
of both topics: it matches each trade to its score and charts them as they arrive. It is
also the first example of another service reading the topics, and it only reads.

![The fraud dashboard](../images/fraud-dashboard.png)

**Adding another service later.** Any service can read either topic without changing
EasyTrade or fraud-detection-service. Give it its own **consumer group** name. Kafka keeps
a separate read position for each group, so every group gets every message, and services
don't take messages from each other. (fraud-dashboard uses no group at all: it reads the
last hour of every partition each time it starts, which suits a page that only keeps
recent data in memory.) For example:

- read `easytrade.fraud-scores` to raise alerts or feed a dashboard,
- read `easytrade.trades` to score trades with a different model, or to keep an audit trail.

The [history database](history/README.md) is a working example of the last one: Kafka Connect
copies both topics into PostgreSQL.

A new group can start at the oldest message still kept, 7 days back, or only take new
ones. Run it in the cluster and connect to the same bootstrap address
(`kafka.confluent.svc.cluster.local:9071`). The [service's
README](../src/fraud-detection-service/README.md#reading-the-topics-from-another-service)
has an example.

Inside Triton, the model repository in [`fraud_triton_model_repo/`](fraud_triton_model_repo)
holds three models:

| Model | Backend | What it does |
| --- | --- | --- |
| `fraud_ensemble` | ensemble | The one that gets called. Takes `raw_input` and chains the two models below. |
| `fraud_preprocessor` | Python | Applies the training `StandardScaler` (`trade_input_scaler.pkl`). |
| `fraud_model` | onnxmlir | The trained network, compiled for the NNPA with IBM zDLC (`model.so`). |

Each trade is sent as one row of 9 numbers, in this order:

| # | Feature | Value sent |
| --- | --- | --- |
| 1 | Account | The account's GUID, hashed to a stable number from 1 to 9 (the model was trained on IDs 1–9). |
| 2 | Instrument | The instrument's GUID, hashed the same way. |
| 3 | Trade succeeded | Option A: always `1`, since scoring happens before the trade. Option B: `1` if it went through, `0` if it failed (for example, not enough money). |
| 4 | Quantity | Number of shares. |
| 5 | Price | Price per share. |
| 6 | Total value | Quantity × price. |
| 7 | Hour of day | 0–23, UTC. |
| 8 | Day of week | 0 (Sunday) – 6, UTC. |
| 9 | Direction | `1` for buy, `0` for sell. |

## Before you start

You need:

- EasyTrade 2.0 running on OpenShift on IBM Z / LinuxONE, installed with
  [`values-openshift-s390x.yaml`](../helm/easytrade/values-openshift-s390x.yaml) as described
  in [docs/openshift-s390x.md](../docs/openshift-s390x.md). The commands below assume the
  project and Helm release are both called `easytrade`.
- `oc` and `helm`, logged in to the cluster.
- An **IBM Cloud API key** that can pull from the IBM Z and LinuxONE Container Registry
  (`icr.io/ibmz`). The [IBM Z and LinuxONE Container Registry
  page](https://ibm.github.io/ibm-z-oss-hub/main/main.html) explains how to get one.
- A storage class that supports `ReadWriteMany` file volumes, such as CephFS or NFS, for the
  5 GiB model volume. If your cluster's default class doesn't, name one that does in
  [`triton-models-pvc.yaml`](triton-models-pvc.yaml). With OpenShift Data Foundation, the
  default is often Ceph RBD, which doesn't work here; use `ocs-storagecluster-cephfs`.
- **For option B only, Kafka.** The files here assume Confluent Platform deployed by
  Confluent for Kubernetes in a project called `confluent`, with a `Kafka` resource named
  `kafka`, as in [Confluent-LinuxONE-Mirror](https://github.com/mmondics/Confluent-LinuxONE-Mirror)
  (its Part 2 deploys it on LinuxONE). Any Kafka works if you change the bootstrap address
  in step 2B and create the topics yourself.

Triton must run in the **same project as EasyTrade**, because broker-service (option A) or
fraud-detection-service (option B) calls it by its service name, `svc-triton-accelerated`.
On a cluster with both s390x and x86 nodes, [`triton.yaml`](triton.yaml) pins Triton to
s390x, where the accelerator is.

## 1. Deploy Triton and the model

Run these from this `fraud-detection/` directory.

**Create the pull secret** for the Triton image. Replace `<your_API_key>` with your key.

```bash
oc -n easytrade create secret docker-registry icr-pullsecret \
    --docker-server=icr.io \
    --docker-username=iamapikey \
    --docker-password=<your_API_key>
```

**Create a volume for the models, and copy the model repository onto it.** A small helper
pod mounts the volume so `oc cp` has somewhere to copy to.

```bash
oc -n easytrade apply -f triton-models-pvc.yaml
oc -n easytrade apply -f model-uploader.yaml
oc -n easytrade wait --for=condition=Ready pod/model-uploader --timeout=5m
oc -n easytrade cp fraud_triton_model_repo model-uploader:/models/
```

If the pod never becomes ready, run `oc -n easytrade describe pvc triton-models-pvc`. A message
such as `multi node access modes are only supported on rbd block type volumes` means the storage
class doesn't support `ReadWriteMany`. Delete the pod and the claim, set `storageClassName` in
`triton-models-pvc.yaml`, and apply both files again.

The pod asks for the `anyuid` policy that you granted when you installed EasyTrade. Without it,
OpenShift can run the pod as a user that can't write to the volume, and the copy fails with
`Permission denied`.

**Deploy Triton.** This creates the `triton-accelerated` deployment and the
`svc-triton-accelerated` service (port 8000 HTTP, 8001 gRPC, 8002 metrics).

```bash
oc -n easytrade apply -f triton.yaml
oc -n easytrade rollout status deploy/triton-accelerated --timeout=10m
```

**Check that all three models are ready.** Each line should end in `200`.

```bash
for m in fraud_model fraud_preprocessor fraud_ensemble; do
  oc -n easytrade exec deploy/triton-accelerated -- \
    curl -s -o /dev/null -w "$m: %{http_code}\n" localhost:8000/v2/models/$m/ready
done
```

```
fraud_model: 200
fraud_preprocessor: 200
fraud_ensemble: 200
```

If a model isn't ready, `oc -n easytrade logs deploy/triton-accelerated` shows why. Most
often the model files didn't land under `/models/fraud_triton_model_repo` on the volume.

Once Triton is ready you can delete the helper pod with
`oc -n easytrade delete pod model-uploader`. The models stay on the volume.

## 2A. Turn on direct scoring

[`values-fraud-detection-direct.yaml`](../helm/easytrade/values-fraud-detection-direct.yaml)
sets `ENABLE_FRAUD_DETECTION` in broker-service. From the repository root:

```bash
helm upgrade easytrade ./helm/easytrade -n easytrade \
  -f ./helm/easytrade/values-openshift-s390x.yaml \
  -f ./helm/easytrade/values-fraud-detection-direct.yaml
oc -n easytrade rollout status deploy/easytrade-broker-service
```

broker-service's settings for this option are in
[`values-openshift-s390x.yaml`](../helm/easytrade/values-openshift-s390x.yaml):

| Variable | Default | Meaning |
| --- | --- | --- |
| `ENABLE_FRAUD_DETECTION` | `"false"` | `"true"` to score trades. The direct values file sets it. |
| `TRITON_FRAUD_URL` | `http://svc-triton-accelerated:8000/v2/models/fraud_ensemble/infer` | Where to send each trade. |
| `FRAUD_PREPROCESSING` | `triton` | `triton` sends raw inputs to `fraud_ensemble`, which scales them. `broker` scales them in broker-service; then set `TRITON_FRAUD_URL` to `.../v2/models/fraud_model/versions/1/infer`. Both give the same score. |

Go on to [step 3](#3-see-it-work).

## 2B. Turn on the Kafka pipeline

**Create the two topics** in the Kafka project. From the repository root:

```bash
oc apply -n confluent -f fraud-detection/kafka-topics.yaml
oc get kafkatopic -n confluent
```

Both `easytrade.trades` and `easytrade.fraud-scores` should show `CREATED`. Each has 3
partitions, 3 replicas and 7 days of retention.

**Turn on the pipeline.** [`values-fraud-detection-kafka.yaml`](../helm/easytrade/values-fraud-detection-kafka.yaml)
points broker-service at Kafka, and starts fraud-detection-service and fraud-dashboard:

```bash
helm upgrade easytrade ./helm/easytrade -n easytrade \
  -f ./helm/easytrade/values-openshift-s390x.yaml \
  -f ./helm/easytrade/values-fraud-detection-kafka.yaml
oc -n easytrade rollout status deploy/easytrade-fraud-detection-service
oc -n easytrade rollout status deploy/easytrade-fraud-dashboard
```

The chart also creates an HTTPS route to the dashboard. Print its address:

```bash
echo "https://$(oc -n easytrade get route fraud-dashboard -o jsonpath='{.spec.host}')"
```

To leave the dashboard out, add `--set fraud-dashboard.enabled=false` to the upgrade.

The file assumes Kafka at `kafka.confluent.svc.cluster.local:9071` (Confluent for
Kubernetes' internal listener) and Triton at `svc-triton-accelerated`. If yours differ,
edit it. fraud-detection-service's other settings are in its
[README](../src/fraud-detection-service/README.md#configuration).

## 3. See it work

Open EasyTrade in a browser, log in (for example `james_norton` / `pass_james_123`),
deposit some money if the account is empty, and buy or sell an instrument.

**Option A:** the score is in broker-service's log, next to the request it sent:

```bash
oc -n easytrade logs deploy/easytrade-broker-service | grep -i fraud
```

```
[15/12/26 03:02:41 | Information] Sending payload to Triton at http://svc-triton-accelerated:8000/v2/models/fraud_ensemble/infer: {"inputs":[{"name":"raw_input","shape":[1,9],"datatype":"FP32","data":[2,1,1,2,148.59969,297.19937,3,2,1]}]} | Entities.Trades.FraudDetection.FraudDetectionClient
[15/12/26 03:02:41 | Information] 🧠 Fraud score for BuyAssets: 0.6875 | Entities.Trades.Service.TradeService
```

**Option B:** open the dashboard at the address printed in step 2B. Each trade appears
within a second or two, with its score; trades scoring 0.70 or more are flagged. A trade
that fails, for example buying more than the account can pay for, still appears, as a
hollow dot.

The score is also in fraud-detection-service's log and on the scores topic:

```bash
oc -n easytrade logs deploy/easytrade-fraud-detection-service | grep "Fraud score"
```

```json
{"level":"info","msg":"🧠 Fraud score for buy trade","score":0.28076172,"tradeId":"...","accountId":"b2e7414c-...","succeeded":true,"features":[7,1,1,2,149.99232,299.98465,16,2,1],"partition":0,"offset":0}
```

To read the scores straight off Kafka, as another service would:

```bash
oc -n confluent exec kafka-0 -c kafka -- kafka-console-consumer \
  --bootstrap-server localhost:9071 --topic easytrade.fraud-scores \
  --group easytrade-readme --from-beginning --property print.key=true
```

In Confluent Control Center, both topics appear under **Topics**, with their messages and
the `fraud-detection-service` consumer group's lag.

If something's missing:

| What you see | Meaning |
| --- | --- |
| A: no fraud lines in broker-service's log | `ENABLE_FRAUD_DETECTION` isn't `"true"`. Check that the `helm upgrade` included `values-fraud-detection-direct.yaml`. |
| A: `Fraud scoring failed, continuing without a score` | broker-service can't reach `TRITON_FRAUD_URL`, or Triton returned an error. Check that its models are ready (step 1). |
| B: broker-service logs `trade events will not be published` | `KAFKA_BOOTSTRAP_SERVERS` isn't set. Check that the `helm upgrade` included `values-fraud-detection-kafka.yaml`. |
| B: broker-service logs `Trade event ... was not delivered` | broker-service can't reach Kafka, or the topic doesn't exist. Check the bootstrap address and `oc get kafkatopic -n confluent`. |
| B: fraud-detection-service or fraud-dashboard isn't ready | `/readyz` fails until a Kafka broker answers. Check its log. |
| B: the dashboard says **Reconnecting…** | The page lost its connection to fraud-dashboard. It reconnects by itself; if it doesn't, check the pod and the route. |
| B: `Could not score trade event, skipping it` | Triton couldn't be reached or returned an error. Check that its models are ready (step 1). |
| B: no score lines, but broker-service publishes | The service only scores trades made after it first started. Make a new trade. |

In every case, trades still go through.

## Switching options or turning it off

Each `helm upgrade` uses only the values files you pass it. Keep the option's file in the
list on every later upgrade, together with any others you use, such as
`values-postgres-persistence.yaml`:

- **To switch options,** run the upgrade with the other option's file instead.
- **To turn fraud detection off,** run the upgrade with neither file.

Switching from B to A, or turning B off, removes fraud-detection-service, fraud-dashboard
and the dashboard's route. The Kafka topics
and their messages stay until you delete them with
`oc delete -n confluent -f fraud-detection/kafka-topics.yaml`.

## Optional: keep a long-term history in PostgreSQL

Option B only. Kafka deletes messages after 7 days. To keep every trade and score for longer,
and query them with SQL, copy both topics into a PostgreSQL database with Kafka Connect.
Follow [history/README.md](history/README.md).

## Optional: send test trades from your workstation

[`training/test_trades_with_triton.py`](training/test_trades_with_triton.py) sends six
made-up trades straight to Triton and prints their scores. It needs Python 3 with
`requests`, and a route to Triton:

```bash
oc -n easytrade expose svc svc-triton-accelerated
export TRITON_ENDPOINT="http://$(oc -n easytrade get route svc-triton-accelerated -o jsonpath='{.spec.host}')/v2/models/fraud_ensemble/infer"
python training/test_trades_with_triton.py
```

If your network blocks plain HTTP (port 80), make an HTTPS route instead with
`oc -n easytrade create route edge --service=svc-triton-accelerated` and use `https://`
in `TRITON_ENDPOINT`.

Sample output (abridged):

```
Test 1: Normal buy, small value
  Input: [4.0, 1.0, 0.0, 10.0, 25.0, 250.0, 14.0, 2.0, 1.0]
  Fraud Score: 0.16943359375

Test 2: Large value trade
  Input: [6.0, 2.0, 1.0, 150.0, 100.0, 15000.0, 10.0, 1.0, 1.0]
  Fraud Score: 0.7109375
...
Test 6: High value failed trade
  Input: [6.0, 2.0, 0.0, 100.0, 200.0, 20000.0, 13.0, 3.0, 0.0]
  Fraud Score: 0.931640625
```

The route exposes Triton to anyone who can reach the cluster's router. Delete it when you're
done: `oc -n easytrade delete route svc-triton-accelerated`.

## Optional: Triton metrics in OpenShift monitoring

Triton publishes Prometheus metrics on port 8002: request counts, inference latency, and
CPU and memory use. The [Triton metrics
docs](https://github.com/triton-inference-server/server/blob/r24.07/docs/user_guide/metrics.md)
list them all.

To look at the raw metrics:

```bash
oc -n easytrade expose svc svc-triton-accelerated --name=triton-metrics --port=8002
curl "http://$(oc -n easytrade get route triton-metrics -o jsonpath='{.spec.host}')/metrics"
```

To collect them in OpenShift's own monitoring, [enable monitoring for user-defined
projects](https://docs.redhat.com/en/documentation/openshift_container_platform/4.18/html/monitoring/configuring-user-workload-monitoring#enabling-monitoring-for-user-defined-projects-uwm_preparing-to-configure-the-monitoring-stack-uwm),
then add the ServiceMonitor:

```bash
oc -n easytrade apply -f servicemonitor.yaml
```

After a minute or two the metrics show up under **Observe → Metrics** in the console. This
query shows the average inference time per model, in microseconds:

```
(sum(rate(nv_inference_compute_infer_duration_us[30s])) by (model))
  / (sum(rate(nv_inference_request_success[30s])) by (model))
```

![Triton inference time in the OpenShift console](../images/triton-metrics-ocp.png)

From there you can forward the metrics to an external Grafana:

![Triton inference time in Grafana](../images/triton-metrics-grafana.png)

## Reference: the model

You don't need this section to run fraud detection. The trained, compiled model is already
in `fraud_triton_model_repo/`.

### Training

[`training/train_fraud_model.py`](training/train_fraud_model.py) trains a small PyTorch
network: 9 inputs → 64 → 32 → 1 with a sigmoid output and dropout 0.2. It uses
`StandardScaler`, and SMOTE to balance the classes. It then exports `model.onnx` and a
confusion matrix plot. Run it from `training/`, where it reads `trade_data.csv`:

```bash
conda create -n fraud-detection python=3.10 -y
conda activate fraud-detection
conda install pandas scikit-learn pytorch onnx matplotlib seaborn requests imbalanced-learn \
  -c pytorch -c conda-forge
cd training
python train_fraud_model.py
```

> **Note:** This script and `trade_data.csv` don't reproduce the model that ships in
> `fraud_triton_model_repo/`. That model and its `trade_input_scaler.pkl` came from a
> different dataset, with features in the order in the [table above](#how-it-works).
> `trade_data.csv` has *Direction* as column 3 and *TradeSucceeded* as column 9. If you
> retrain, make the column order match what broker-service and fraud-detection-service send. Then replace both
> `model.so` and `trade_input_scaler.pkl`, and update the means and scales in
> broker-service's `FraudPreprocessor.cs` and fraud-detection-service's `fraud/preprocess.go`
> if you scale the inputs outside Triton.

### Compiling for the NNPA

Triton's onnxmlir backend runs a shared library that [IBM zDLC](https://github.com/IBM/zDLC)
builds from the ONNX model. zDLC is an s390x image, so run this on an s390x Linux host,
after logging in to `icr.io` with `podman login icr.io -u iamapikey`:

```bash
# from the directory that holds model.onnx
podman run --rm --privileged -v "$PWD":/workdir:z \
    icr.io/ibmz/zdlc:4.2.0 \
    --EmitLib --O3 --mcpu=z16 --mtriple=s390x-ibm-loz --maccel=NNPA \
    model.onnx
```

This writes `model.so` next to `model.onnx`. Copy it to
`fraud_triton_model_repo/fraud_model/1/model.so`. Then copy the model repository to the
volume again and restart Triton with
`oc -n easytrade rollout restart deploy/triton-accelerated`. A library built for z16 also
runs on z17.
