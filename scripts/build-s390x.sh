#!/bin/bash
# Build the EasyTrade 2.0 service images with podman on an s390x (IBM Z /
# LinuxONE) host and, optionally, push them. Build contexts mirror
# compose.build.yaml. db-mssql is skipped: MSSQL has no s390x image.
#
# Usage (from the repository root):
#   REGISTRY=quay.io/<you> IMAGE_PREFIX=easytrade- TAG=2.0-s390x scripts/build-s390x.sh [--push] [service ...]
#
# Images are named $REGISTRY/$IMAGE_PREFIX<service>:$TAG, for example
# quay.io/<you>/easytrade-broker-service:2.0-s390x. For a registry that allows
# nested paths, such as the OpenShift internal registry, leave IMAGE_PREFIX
# empty and point REGISTRY at the project: .../<namespace>/broker-service.
#
# With no services named, every service is built. Per-service logs go to
# ./build-logs/<service>.log.
#
# On RHEL, podman refuses short image names such as "postgres:16-alpine"
# without a TTY. Allow them once with:
#   printf 'unqualified-search-registries = ["docker.io"]\nshort-name-mode = "permissive"\n' \
#     >> ~/.config/containers/registries.conf

set -u

REGISTRY="${REGISTRY:?set REGISTRY, e.g. quay.io/<you>}"
IMAGE_PREFIX="${IMAGE_PREFIX:-}"
TAG="${TAG:-2.0-s390x}"
PUSH=false
SERVICES=()
for arg in "$@"; do
  case "$arg" in
    --push) PUSH=true ;;
    *) SERVICES+=("$arg") ;;
  esac
done

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
LOG_DIR="$ROOT/build-logs"
mkdir -p "$LOG_DIR"

# Upstream's <Dockerfile>.dockerignore files are allowlists such as
# "!db-adapter/**/*.go" that podman/buildah doesn't apply the way Docker does
# (it drops Go subpackages). Use a neutral ignore file instead that only keeps
# local build output out of the context.
IGNORE_FILE="$(mktemp)"
trap 'rm -f "$IGNORE_FILE"' EXIT
printf '**/node_modules\n**/bin\n**/obj\n**/build\n**/dist\n**/.gradle\n**/proto/*.go\n' > "$IGNORE_FILE"

# name|context (relative to src/)|Dockerfile (relative to context; empty = Dockerfile)
SPECS=(
  "db-postgres|db/postgres|"
  "db-adapter|.|db-adapter/Dockerfile"
  "user-service|.|user-service/Dockerfile"
  "pricing-service|.|pricing-service/Dockerfile"
  "background-service|.|background-service/Dockerfile"
  "feature-flag-service|feature-flag-service|"
  "offer-service|.|offer-service/Dockerfile"
  "reverse-proxy|reverse-proxy|"
  "credit-card-order-service|.|credit-card-order-service/Dockerfile"
  "broker-service|.|broker-service/Dockerfile"
  "fraud-detection-service|.|fraud-detection-service/Dockerfile"
  "fraud-dashboard|.|fraud-dashboard/Dockerfile"
  "frontend|frontend|"
  "loadgen|loadgen|"
)

RESULTS=()
for spec in "${SPECS[@]}"; do
  IFS='|' read -r name ctx dockerfile <<<"$spec"
  if [ ${#SERVICES[@]} -gt 0 ] && [[ ! " ${SERVICES[*]} " == *" $name "* ]]; then
    continue
  fi
  image="$REGISTRY/$IMAGE_PREFIX$name:$TAG"
  args=(--pull=newer --ignorefile "$IGNORE_FILE" -t "$image")
  [ -n "$dockerfile" ] && args+=(-f "$ROOT/src/$ctx/$dockerfile")

  echo "=== $name -> $image"
  if ! podman build "${args[@]}" "$ROOT/src/$ctx" >"$LOG_DIR/$name.log" 2>&1; then
    RESULTS+=("$name: build FAILED (see build-logs/$name.log)")
    continue
  fi
  if $PUSH; then
    if podman push "$image" >>"$LOG_DIR/$name.log" 2>&1; then
      RESULTS+=("$name: built and pushed")
    else
      RESULTS+=("$name: built, push FAILED (see build-logs/$name.log)")
    fi
  else
    RESULTS+=("$name: built")
  fi
done

echo
printf '%s\n' "${RESULTS[@]}"
