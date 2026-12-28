# Running on OpenShift on IBM Z / LinuxONE (s390x)

EasyTrade runs on OpenShift on IBM Z and LinuxONE with Postgres as its database.
Prebuilt s390x images are on quay.io as `quay.io/mmondics/easytrade-<service>:2.0-s390x`
(`2.0.1-s390x` for `fraud-dashboard`, `2.0.1-s390x-fraud-kafka` for `broker-service`),
and `helm/easytrade/values-openshift-s390x.yaml` points the Helm chart at them.
To use them, skip to [Prepare the project](#2-prepare-the-project). To build your
own, start with step 1.

## What differs from the default build

Most base images are already multi-arch. These changes make the rest build and
run on s390x:

| Service | Change | Why |
| --- | --- | --- |
| `db` | Postgres instead of MSSQL | MSSQL has no s390x image. |
| `broker-service` | Builds on Ubuntu 26.04 and runs on Red Hat `ubi9/dotnet-100-aspnet` | Microsoft's .NET images have no s390x build. `Grpc.Tools` ships `protoc` and the gRPC C# plugin only for x86 and ARM, so the build uses Ubuntu's `protoc` and compiles the C# plugin from the gRPC source. The Confluent.Kafka package has no s390x librdkafka and UBI 9's is too old, so librdkafka is compiled from source on UBI 9. |
| `credit-card-order-service` | Runtime image `eclipse-temurin:*-jre-resolute` | The Alpine JRE image has no s390x build. |
| `frontend` | Build stage on `node:*-trixie-slim` | Rollup publishes a native binary for `linux-s390x-gnu` but not `linux-s390x-musl` (Alpine). |
| `offer-service` | Falls back to a pass-through formatter for generated code | `dprint-node`, which ts-proto uses to format generated code, has no s390x build. The generated code is the same, just not pretty-printed. |
| `loadgen` | Uses Firefox ESR, and is off by default | Chromium isn't packaged for s390x. background-service still generates synthetic traffic. |

The broker-service and loadgen builds fetch packages over HTTPS, since some
networks block plain-HTTP package mirrors.

## 1. Build the images

On an s390x Linux host with podman, from a clone of this branch:

```bash
podman login quay.io   # or whichever registry you push to
REGISTRY=quay.io/<you> IMAGE_PREFIX=easytrade- TAG=2.0-s390x scripts/build-s390x.sh --push
```

This produces `quay.io/<you>/easytrade-<service>:2.0-s390x`. quay.io creates new
repositories as private, so make them public, or give the cluster a pull secret.

To rebuild specific services, name them: `scripts/build-s390x.sh --push broker-service frontend`.
Logs go to `build-logs/<service>.log`.

On RHEL, podman won't resolve short image names such as `postgres:16-alpine`
without a TTY. Allow it once:

```bash
printf 'unqualified-search-registries = ["docker.io"]\nshort-name-mode = "permissive"\n' \
  >> ~/.config/containers/registries.conf
```

!!! note "Pushing to the OpenShift internal registry"
    Set `REGISTRY` to the registry's route plus your project, for example
    `default-route-openshift-image-registry.apps.<cluster>/easytrade`, leave
    `IMAGE_PREFIX` unset, and log in with
    `oc whoami -t | podman login -u $(oc whoami) --password-stdin <route>`.
    Pods pull through the service address
    `image-registry.openshift-image-registry.svc:5000/easytrade`; see step 3.

## 2. Prepare the project

```bash
oc new-project easytrade

# nginx (frontend, reverse-proxy), Postgres and the services' own non-root
# user need to run as the user their image specifies. Don't do this in production.
oc adm policy add-scc-to-group anyuid system:serviceaccounts:easytrade
```

## 3. Install

```bash
helm install easytrade ./helm/easytrade -n easytrade \
  -f ./helm/easytrade/values-openshift-s390x.yaml
```

That uses the prebuilt quay.io images. If you built your own, change the
per-service `image.repository` values in `values-openshift-s390x.yaml` to your
repositories. For images in the internal registry, remove those per-service
values instead and set
`global.image.baseRepository=image-registry.openshift-image-registry.svc:5000/easytrade`.

The values file has the chart create an HTTPS route to the app, named `easytrade`
(`reverse-proxy.route` in the values). Print its address:

```bash
oc -n easytrade get route easytrade -o jsonpath='{.spec.host}'
```

If you created that route yourself with an earlier version of these instructions, the
next `helm upgrade` stops with `Route "easytrade" ... exists and cannot be imported into
the current release`. Hand the route to Helm first, then upgrade again:

```bash
oc -n easytrade label route easytrade app.kubernetes.io/managed-by=Helm
oc -n easytrade annotate route easytrade \
  meta.helm.sh/release-name=easytrade meta.helm.sh/release-namespace=easytrade
```

Log in as `james_norton` / `pass_james_123`.

If you rebuild an image under the same tag, the chart's `IfNotPresent` pull
policy keeps the old one on the node. Add
`--set <service>.image.pullPolicy=Always` to `helm upgrade` for the services you
rebuilt.

## Mixed-architecture clusters

An OpenShift cluster can have both s390x and x86 (amd64) compute nodes. To check yours:

```bash
oc get nodes -l node-role.kubernetes.io/worker -L kubernetes.io/arch
```

On such a cluster, add
[`values-openshift-mixed-arch.yaml`](https://github.com/mmondics/easytrade/blob/main/helm/easytrade/values-openshift-mixed-arch.yaml)
after the s390x values file in step 3:

```bash
helm install easytrade ./helm/easytrade -n easytrade \
  -f ./helm/easytrade/values-openshift-s390x.yaml \
  -f ./helm/easytrade/values-openshift-mixed-arch.yaml
```

This splits the services like this:

| Runs on s390x (quay.io images) | Runs on amd64 (Dynatrace's upstream `2.4.0` images) |
| --- | --- |
| `db-postgres`, `db-adapter`, `broker-service`, `offer-service`, `fraud-detection-service`, `fraud-dashboard` | `frontend`, `reverse-proxy`, `user-service`, `pricing-service`, `feature-flag-service`, `credit-card-order-service`, `background-service`, `loadgen` |

The data and trading tier stays on IBM Z, next to the Triton fraud model, which
[`fraud-detection/triton.yaml`](https://github.com/mmondics/easytrade/blob/main/fraud-detection/triton.yaml)
also pins to s390x. offer-service is on s390x only because its quay.io image fixes a
bug that upstream's `2.4.0` still has. loadgen is on: on x86 it can use upstream's Chromium image.

Every image is built for a single architecture, so every service has a `nodeSelector`.
To move a service to the other architecture, change both its `nodeSelector` and its
image in the values file. A pod that lands on the wrong kind of node crashes with
`exec format error`.

Don't use the s390x values file alone on a mixed cluster. It sets no node selectors,
so some s390x images would be scheduled onto x86 nodes.

## Fraud detection

EasyTrade can score every quick buy and sell with a fraud detection model running on an
NVIDIA Triton Inference Server, using the IBM Z / LinuxONE on-chip AI accelerator. Trades
reach the model either directly from broker-service, or through a Kafka pipeline with
fraud-detection-service and a live dashboard, fraud-dashboard. The Kafka option can also
keep a long-term history of trades and scores in PostgreSQL. It's all off by default. To
deploy Triton and turn on either option, follow
[fraud-detection/README.md](https://github.com/mmondics/easytrade/blob/main/fraud-detection/README.md).
