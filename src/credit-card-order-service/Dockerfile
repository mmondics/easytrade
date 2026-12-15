FROM eclipse-temurin:21.0.13.1_2-jdk-resolute@sha256:bafa85c7fec16609937ed516e7d9218ff5b9a1f09eb8d61fb58be9ecbcf37b67 AS build

WORKDIR /src
COPY ["proto/common.proto", "proto/credit_card_order_service.proto", "credit-card-order-service/src/main/proto/"]
COPY ["credit-card-order-service/build.gradle", "credit-card-order-service/settings.gradle", "credit-card-order-service/gradlew", "credit-card-order-service/"]
COPY ["credit-card-order-service/gradle", "credit-card-order-service/gradle"]

WORKDIR /src/credit-card-order-service
RUN ./gradlew dependencies

COPY ["credit-card-order-service/src", "./src"]

RUN ./gradlew test bootJar

# The Alpine JRE image has no s390x build; the Ubuntu (resolute) one does.
FROM eclipse-temurin:21.0.13.1_2-jre-resolute

ARG GIT_COMMIT=unspecified
ENV DT_LIVEDEBUGGER_COMMIT=$GIT_COMMIT

ARG GIT_ORIGIN=unspecified
ENV DT_LIVEDEBUGGER_REMOTE_ORIGIN=$GIT_ORIGIN

RUN groupadd --system --gid 10001 easytrade \
    && useradd --system --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin \
       --uid 10001 --gid easytrade easytrade
WORKDIR /app
USER 10001:10001

COPY --from=build ["/src/credit-card-order-service/build/libs/*.jar", "app.jar"]

CMD ["java", "-jar", "app.jar"]
