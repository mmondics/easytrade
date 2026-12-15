FROM node:24.22.1-alpine3.23@sha256:0468540aa58203ff9e40c2aab3907c52644ab818af6176b1c70a026137dc92a2 AS build

RUN apk add --no-cache protoc protobuf-dev

WORKDIR /src
COPY ["proto/", "proto/"]
COPY ["offer-service/*.json", "offer-service/generate-proto.sh", "offer-service/"]
COPY ["offer-service/src", "offer-service/src"]

WORKDIR /src/offer-service
# ts-proto formats generated code with dprint-node, a native module with no
# s390x build. Where it can't load, swap in a pass-through stub: the generated
# code is the same, just not pretty-printed.
RUN npm ci \
    && node -e "try { require('dprint-node') } catch (e) { require('fs').writeFileSync(require.resolve('dprint-node'), 'module.exports = { format: (file, code) => code };\n'); console.log('dprint-node unavailable on this platform; using pass-through formatter') }" \
    && npm run build

FROM node:24.22.1-alpine3.23@sha256:0468540aa58203ff9e40c2aab3907c52644ab818af6176b1c70a026137dc92a2 AS dev

RUN apk upgrade --no-cache \
    && addgroup -S -g 10001 easytrade \
    && adduser -S -D -H -h /nonexistent -s /sbin/nologin -u 10001 -G easytrade easytrade
WORKDIR /app

COPY ["offer-service/package.json", "offer-service/package-lock.json", "./"]

RUN npm ci --omit=dev \
    && npm cache clean --force

COPY --from=build ["/src/offer-service/dist", "./dist"]

USER 10001:10001

CMD [ "node", "./dist/src/app.js" ]
