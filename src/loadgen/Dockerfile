FROM node:24.22.1-trixie-slim@sha256:43b9ba1142b8dcf33fa8f922ca1be85714adc444e0586c7cf7726daaeabc1bea AS builder

# Puppeteer's bundled Chrome has no linux-s390x build, so don't download it.
# The runtime stage uses Debian's Firefox ESR instead.
ENV PUPPETEER_SKIP_DOWNLOAD=true

WORKDIR /usr/src/app

COPY ["./", "./"]

RUN npm ci \
    && npm run build

FROM node:24.22.1-trixie-slim@sha256:43b9ba1142b8dcf33fa8f922ca1be85714adc444e0586c7cf7726daaeabc1bea AS dev

# Chromium isn't packaged for s390x (Debian, Alpine and Fedora all lack it), but
# Firefox ESR is, and Puppeteer can drive Firefox over WebDriver BiDi.
ENV PUPPETEER_SKIP_DOWNLOAD=true \
    PUPPETEER_BROWSER=firefox \
    PUPPETEER_EXECUTABLE_PATH=/usr/bin/firefox-esr

WORKDIR /usr/src/app

# The slim image has no CA certificates. Borrow a bundle so apt can use HTTPS
# mirrors (plain-HTTP mirrors are blocked on some networks), then install
# ca-certificates properly.
COPY --from=docker.io/library/buildpack-deps:trixie-curl ["/etc/ssl/certs/ca-certificates.crt", "/etc/ssl/certs/ca-certificates.crt"]

RUN sed -i 's#http://#https://#g' /etc/apt/sources.list.d/debian.sources \
    && echo 'Acquire::https::CAInfo "/etc/ssl/certs/ca-certificates.crt";' > /etc/apt/apt.conf.d/99ca-bundle \
    && apt-get update \
    && apt-get upgrade -y \
    && apt-get install -y --no-install-recommends ca-certificates firefox-esr fonts-liberation dumb-init curl unzip \
    && rm -f /etc/apt/apt.conf.d/99ca-bundle \
    && rm -rf /var/lib/apt/lists/*

COPY ["package.json", "package-lock.json", "./"]

RUN npm ci --omit=dev \
    && npm cache clean --force

COPY --from=builder ["/usr/src/app/build", "./build"]

ENTRYPOINT [ "/usr/bin/dumb-init", "--" ]
CMD [ "node", "./build/src/main.js" ]
