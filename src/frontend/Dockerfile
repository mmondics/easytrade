# Debian (glibc) rather than Alpine (musl): Rollup's native binary is published
# for linux-s390x-gnu but not linux-s390x-musl. Only the build stage changes;
# the built static files are still served by nginx below.
FROM node:24.22.1-trixie-slim@sha256:43b9ba1142b8dcf33fa8f922ca1be85714adc444e0586c7cf7726daaeabc1bea AS build

WORKDIR /app

COPY [".", "."]

RUN npm install \
    && npm run build-test \
    && npm run build

FROM nginx:1.31.9-alpine3.24-slim@sha256:5bfced78d24d644270bedb0a9968697042e38d5c03fb6354603df025279c1cbe

WORKDIR /app

COPY --from=build ["/app/dist", "."]

RUN rm /etc/nginx/conf.d/default.conf

COPY ["nginx.conf", "/etc/nginx/nginx.conf"]

CMD ["nginx", "-g", "daemon off;"]
