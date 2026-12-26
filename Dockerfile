# Build stages run on the build machine's own architecture and cross-compile.
FROM --platform=$BUILDPLATFORM node:20.20.2-bookworm-slim AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --ignore-scripts
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.26.12-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY web/embed.go web/
COPY --from=web /src/web/dist/ web/dist/
ARG TARGETOS TARGETARCH TARGETVARIANT
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} \
    go build -trimpath -ldflags "-s -w" -o /out/adsb-explorer ./cmd/adsb-explorer

# Debian 12: Debian 13 no longer has dump1090-mutability.
FROM debian:bookworm-20261218-slim
RUN apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
        ca-certificates dump1090-mutability tzdata \
    && apt-get clean \
    && find /var/lib/apt/lists -type f -delete \
    && groupadd --gid 10001 adsb \
    && useradd --uid 10001 --gid 10001 --no-create-home --home-dir /data --shell /usr/sbin/nologin adsb \
    && install -d -o 10001 -g 10001 -m 0700 /data \
    && install -d -o 10001 -g 10001 -m 0755 /run/adsb-decoder
COPY LICENSE THIRD_PARTY_LICENSES.md /usr/share/doc/adsb-explorer/
COPY --from=build /out/adsb-explorer /usr/local/bin/adsb-explorer

ENV DECODER_MODE=process \
    AIRCRAFT_JSON=/run/adsb-decoder/aircraft.json \
    APP_DATA_DIR=/data
# No config.json here: settings come from environment variables.
WORKDIR /
USER 10001:10001
EXPOSE 8095
ENTRYPOINT ["/usr/local/bin/adsb-explorer"]
