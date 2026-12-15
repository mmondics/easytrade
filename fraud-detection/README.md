# Fraud detection on the IBM Z / LinuxONE AI accelerator

This directory adds real-time fraud scoring to EasyTrade. Each time a user makes a quick
buy or sell, broker-service sends the trade to a small neural network running on
**IBM Z Accelerated for NVIDIA Triton Inference Server**. That server runs the model on
the on-chip AI accelerator (NNPA) of IBM z16 / z17 and LinuxONE 4 / 5. The model returns
a score between 0 (looks normal) and 1 (looks suspicious), and broker-service logs it.

The score is informational. It never blocks a trade, and if Triton is down the trade goes
ahead without a score.

- [How it works](#how-it-works)
- [Before you start](#before-you-start)
- [1. Deploy Triton and the model](#1-deploy-triton-and-the-model)
- [2. Turn on fraud scoring in broker-service](#2-turn-on-fraud-scoring-in-broker-service)
- [3. See it work](#3-see-it-work)
- [Optional: send test trades from your workstation](#optional-send-test-trades-from-your-workstation)
- [Optional: Triton metrics in OpenShift monitoring](#optional-triton-metrics-in-openshift-monitoring)
- [Reference: the model](#reference-the-model)

## How it works

```mermaid
flowchart LR
    user([User]) -->|quick buy / sell| broker[broker-service]
    broker -->|9 raw features<br/>HTTP, KServe v2| ensemble
    subgraph triton[Triton Inference Server pod]
        ensemble[fraud_ensemble] --> pre["fraud_preprocessor<br/>(Python, scales inputs)"]
        pre --> model["fraud_model<br/>(onnx-mlir .so on NNPA)"]
    end
    model -->|score 0..1| broker
    broker -->|logs score, places trade| db-adapter
```

The model repository in [`fraud_triton_model_repo/`](fraud_triton_model_repo) holds three
Triton models:

| Model | Backend | What it does |
| --- | --- | --- |
| `fraud_ensemble` | ensemble | The one broker-service calls. Takes `raw_input` and chains the two models below. |
| `fraud_preprocessor` | Python | Applies the training `StandardScaler` (`trade_input_scaler.pkl`). |
| `fraud_model` | onnxmlir | The trained network, compiled for the NNPA with IBM zDLC (`model.so`). |

broker-service sends one row of 9 numbers, in this order:

| # | Feature | Value broker-service sends |
| --- | --- | --- |
| 1 | Account | The account's GUID, hashed to a stable number from 1 to 9 (the model was trained on IDs 1–9). |
| 2 | Instrument | The instrument's GUID, hashed the same way. |
| 3 | Trade succeeded | Always `1`. Scoring happens before the trade is placed. |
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
- A default storage class, or one you name in
  [`triton-models-pvc.yaml`](triton-models-pvc.yaml). The volume is 5 GiB.

Triton must run in the **same project as EasyTrade**, because broker-service calls it by its
service name, `svc-triton-accelerated`. On a cluster with both s390x and x86 nodes,
[`triton.yaml`](triton.yaml) pins Triton to s390x, where the accelerator is.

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

## 2. Turn on fraud scoring in broker-service

`values-openshift-s390x.yaml` already runs the broker-service image with fraud scoring
built in (`quay.io/mmondics/easytrade-broker-service:2.0-s390x-fraud`) and points it at
Triton. It only needs switching on. From the repository root:

```bash
helm upgrade easytrade ./helm/easytrade -n easytrade \
  -f ./helm/easytrade/values-openshift-s390x.yaml \
  --set broker-service.env.ENABLE_FRAUD_DETECTION=true
```

That lasts until the next `helm upgrade` without the `--set`. To keep it on, set
`ENABLE_FRAUD_DETECTION: "true"` under `broker-service.env` in the values file.

The broker-service settings:

| Variable | Default in the values file | Meaning |
| --- | --- | --- |
| `ENABLE_FRAUD_DETECTION` | `"false"` | `"true"` to score trades. |
| `TRITON_FRAUD_URL` | `http://svc-triton-accelerated:8000/v2/models/fraud_ensemble/infer` | Where to send each trade. |
| `FRAUD_PREPROCESSING` | `triton` | `triton` sends raw features to `fraud_ensemble`, which scales them. `broker` scales them in broker-service and sends them straight to `fraud_model`. |

To use `broker` mode, also point the URL at the model itself:

```bash
--set broker-service.env.FRAUD_PREPROCESSING=broker \
--set broker-service.env.TRITON_FRAUD_URL=http://svc-triton-accelerated:8000/v2/models/fraud_model/versions/1/infer
```

Both modes give the same score. `broker` mode saves one hop inside Triton.

## 3. See it work

Open EasyTrade in a browser, log in (for example `james_norton` / `pass_james_123`),
deposit some money if the account is empty, and buy or sell an instrument. Then:

```bash
oc -n easytrade logs deploy/easytrade-broker-service | grep -i fraud
```

You should see the request and the score for each trade:

```
[15/12/26 03:02:41 | Information] Sending payload to Triton at http://svc-triton-accelerated:8000/v2/models/fraud_ensemble/infer: {"inputs":[{"name":"raw_input","shape":[1,9],"datatype":"FP32","data":[2,1,1,2,148.59969,297.19937,3,2,1]}]} | Entities.Trades.FraudDetection.FraudDetectionClient
[15/12/26 03:02:41 | Information] 🧠 Fraud score for BuyAssets: 0.6875 | Entities.Trades.Service.TradeService
```

| What you see | Meaning |
| --- | --- |
| No fraud lines at all | `ENABLE_FRAUD_DETECTION` isn't `"true"`, or the pod still runs an image without fraud scoring. Check with `oc -n easytrade get deploy easytrade-broker-service -o yaml \| grep -A1 -E 'image:\|ENABLE_FRAUD'`. |
| `Fraud scoring failed, continuing without a score` | broker-service can't reach `TRITON_FRAUD_URL`, or Triton returned an error. Check that Triton is in the same project and its models are ready (step 1). The trade still goes through. |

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
> retrain, make the column order match what broker-service sends. Then replace both
> `model.so` and `trade_input_scaler.pkl`, and update the means and scales in
> broker-service's `FraudPreprocessor.cs` if you use `broker` mode.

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
