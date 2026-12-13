FROM oven/bun:1@sha256:0733e50325078969732ebe3b15ce4c4be5082f18c4ac1a0f0ca4839c2e4e42a7 AS builder

WORKDIR /build/web
COPY web/package.json web/bun.lock ./
RUN bun install --frozen-lockfile
COPY ./web ./
COPY ./VERSION /build/VERSION
RUN DISABLE_ESLINT_PLUGIN='true' VITE_REACT_APP_VERSION=$(cat /build/VERSION) bun run build

FROM golang:1.26.1-alpine@sha256:2389ebfa5b7f43eeafbd6be0c3700cc46690ef842ad962f6c5bd6be49ed82039 AS builder2
ENV GO111MODULE=on CGO_ENABLED=0 GOWORK=off

ARG TARGETOS
ARG TARGETARCH
ENV GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64}
ENV GOEXPERIMENT=greenteagc

WORKDIR /build

ADD go.mod go.sum ./
# relaykit is a local submodule referenced via replace; its go.mod must be
# present for go mod download to resolve the main module graph.
ADD relaykit/go.mod ./relaykit/go.mod
ADD third_party/minivpn/go.mod ./third_party/minivpn/go.mod
RUN go mod download

COPY . .
COPY --from=builder /build/web/dist ./web/dist
RUN go build -ldflags "-s -w -X 'github.com/QuantumNous/new-api/common.Version=$(cat VERSION)'" -o new-api
# Optional psiphon-tunnel-core binary for OpenCode Psiphon proxy support
RUN apk add --no-cache git \
    && (git clone --depth 1 https://github.com/Psiphon-Labs/psiphon-tunnel-core.git /tmp/psiphon-tunnel-core \
        && cd /tmp/psiphon-tunnel-core/ConsoleClient \
        && (GOTOOLCHAIN=local CGO_ENABLED=0 GOEXPERIMENT="" go build -tags "PSIPHON_DISABLE_QUIC,PSIPHON_DISABLE_INPROXY" -ldflags "-s -w" -o /build/psiphon-tunnel-core . \
            || GOTOOLCHAIN=local CGO_ENABLED=0 GOEXPERIMENT="" go build -tags "PSIPHON_DISABLE_QUIC" -ldflags "-s -w" -o /build/psiphon-tunnel-core . \
            || GOTOOLCHAIN=local CGO_ENABLED=0 GOEXPERIMENT="" go build -tags "PSIPHON_DISABLE_INPROXY" -ldflags "-s -w" -o /build/psiphon-tunnel-core . \
            || GOTOOLCHAIN=local CGO_ENABLED=0 GOEXPERIMENT="" go build -ldflags "-s -w" -o /build/psiphon-tunnel-core .) \
        && rm -rf /tmp/psiphon-tunnel-core) || touch /build/psiphon-tunnel-core

FROM debian:bookworm-slim@sha256:f06537653ac770703bc45b4b113475bd402f451e85223f0f2837acbf89ab020a
ENV GODEBUG=tlsrsakex=1,x509sha1=1,tls10server=1,x509negativeserial=1

RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates tzdata libasan8 wget curl ffmpeg poppler-utils python3 python3-pip python3-venv php-cli bubblewrap \
    && pip3 install --no-cache-dir --break-system-packages modal \
    && rm -rf /var/lib/apt/lists/* \
    && update-ca-certificates \
    && mkdir -p /data/uploads/videos/watermark /app/logs \
    && chown -R 10001:10001 /data /app/logs

COPY --from=builder2 /build/new-api /
COPY --from=builder2 /build/psiphon-tunnel-core /usr/local/bin/psiphon-tunnel-core
RUN if [ -s /usr/local/bin/psiphon-tunnel-core ]; then chmod +x /usr/local/bin/psiphon-tunnel-core; else rm -f /usr/local/bin/psiphon-tunnel-core; fi
COPY --from=builder2 /build/worker/binaries /worker/binaries
COPY --from=builder2 /build/worker/binaries /data/worker/binaries
COPY LICENSE NOTICE THIRD-PARTY-LICENSES.md /licenses/
RUN chown -R 10001:10001 /data /app/logs
EXPOSE 3000
WORKDIR /data
USER 10001:10001
ENTRYPOINT ["/new-api"]
