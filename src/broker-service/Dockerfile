# librdkafka stage: the native Kafka client library that Confluent.Kafka wraps. Its NuGet
# package (librdkafka.redist) has no s390x build and UBI 9 packages only librdkafka 1.6,
# which is too old for Confluent.Kafka 2.x, so it is compiled from source here, on UBI 9
# so that it links against the same C library as the runtime image. SASL, curl (OAuth)
# and external zstd/lz4 are left out to avoid runtime dependencies the image lacks;
# librdkafka falls back to its bundled lz4.
FROM registry.access.redhat.com/ubi9/ubi:latest AS librdkafka

ARG LIBRDKAFKA_VERSION=2.16.0

RUN dnf install -y --setopt=install_weak_deps=False \
       gcc gcc-c++ make openssl-devel zlib-devel pkgconf-pkg-config tar gzip \
    && dnf clean all

RUN mkdir /tmp/librdkafka \
    && curl -fsSL "https://github.com/confluentinc/librdkafka/archive/refs/tags/v${LIBRDKAFKA_VERSION}.tar.gz" \
       | tar -xz -C /tmp/librdkafka --strip-components=1 \
    && cd /tmp/librdkafka \
    && ./configure --prefix=/usr/local --disable-sasl --disable-curl \
       --disable-zstd --disable-lz4-ext --disable-gssapi \
    && make -C src -j"$(nproc)" \
    && install -D -m 0755 src/librdkafka.so.1 /opt/librdkafka/librdkafka.so.1 \
    && rm -rf /tmp/librdkafka

# Build stage: Ubuntu 26.04, which packages the .NET 10 SDK and protoc for s390x.
# The Grpc.Tools NuGet package bundles protoc and the gRPC C# plugin only for
# x86/x64/arm64, so on s390x the build uses system binaries instead
# (PROTOBUF_PROTOC / GRPC_PROTOC_PLUGIN). Ubuntu no longer packages the C#
# plugin, so it is compiled from the gRPC release matching Ubuntu's gRPC (1.51)
# against Ubuntu's libprotoc. buildpack-deps ships ca-certificates, so apt can
# use HTTPS mirrors (plain-HTTP mirrors are blocked on some networks).
FROM docker.io/library/buildpack-deps:resolute-curl AS build

ARG GRPC_VERSION=1.51.1

RUN sed -i 's#http://#https://#g' /etc/apt/sources.list.d/ubuntu.sources \
    && apt-get update \
    && apt-get install -y --no-install-recommends \
       dotnet-sdk-10.0 protobuf-compiler libprotoc-dev g++ \
    && rm -rf /var/lib/apt/lists/*

RUN mkdir /tmp/grpc \
    && curl -fsSL "https://github.com/grpc/grpc/archive/refs/tags/v${GRPC_VERSION}.tar.gz" \
       | tar -xz -C /tmp/grpc --strip-components=1 \
         "grpc-${GRPC_VERSION}/src/compiler" "grpc-${GRPC_VERSION}/include" \
    && cd /tmp/grpc \
    && g++ -std=c++17 -O2 -I. -Iinclude \
       src/compiler/csharp_plugin.cc src/compiler/csharp_generator.cc \
       -lprotoc -lprotobuf -o /usr/local/bin/grpc_csharp_plugin \
    && rm -rf /tmp/grpc

ENV PROTOBUF_PROTOC=/usr/bin/protoc \
    GRPC_PROTOC_PLUGIN=/usr/local/bin/grpc_csharp_plugin \
    DOTNET_CLI_TELEMETRY_OPTOUT=1

WORKDIR /src
COPY ["proto/", "proto/"]
COPY ["broker-service/", "broker-service/"]

WORKDIR /src/broker-service
RUN dotnet test test/BrokerService.test.csproj \
    && dotnet publish src/BrokerService.csproj -o /publish

# Runtime stage: Red Hat UBI 9 ASP.NET Core 10 runtime (multi-arch, includes s390x).
# Use dotnet-100-aspnet: dotnet-100-runtime has only Microsoft.NETCore.App.
FROM registry.access.redhat.com/ubi9/dotnet-100-aspnet:latest AS runtime

# fix a problem with inotify instance limit
# https://stackoverflow.com/a/67111195
ENV DOTNET_HOSTBUILDER__RELOADCONFIGONCHANGE=false

WORKDIR /app
COPY --from=build ["/publish", "./"]

# Native Kafka client for trade events (see the librdkafka stage). It goes in the app
# directory as librdkafka.so, the name Confluent.Kafka imports, so .NET finds it there.
# (Confluent.Kafka's Library.Load(path) needs libdl.so, which glibc 2.34+ no longer has.)
# Fail the build if the runtime image is missing a library it links against.
COPY --from=librdkafka ["/opt/librdkafka/librdkafka.so.1", "/app/librdkafka.so"]
RUN ! ldd /app/librdkafka.so | grep "not found"

# UBI .NET images run as the non-root user 1001 (group 0), which also works with
# the arbitrary UIDs OpenShift assigns.
USER 1001

ENV ASPNETCORE_ENVIRONMENT=Development
ENV DOTNET_SYSTEM_GLOBALIZATION_INVARIANT=false
# UBI .NET images default ASPNETCORE_HTTP_PORTS to 8080, matching the service port.
ENV ASPNETCORE_HTTP_PORTS=8080

ENTRYPOINT ["dotnet", "BrokerService.dll"]
