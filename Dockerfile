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

# This root is copied as data, never mounted from the API host's live /usr or
# /etc. Node 24.5+ provides built-in checked HTTP_PROXY/HTTPS_PROXY support.
FROM node:24.24.0-bookworm-slim@sha256:57701ab7c5e907b8a28c043c4ae5dad66156fc2016bc05602f07d688cf2c0202 AS sandbox-node
FROM debian:bookworm-slim@sha256:f06537653ac770703bc45b4b113475bd402f451e85223f0f2837acbf89ab020a AS sandbox-runtime
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl python3 python3-pip python3-venv python3-dev php-cli ruby lua5.4 iproute2 iputils-ping dnsutils golang-go build-essential pkg-config git libatomic1 libstdc++6 \
    && update-ca-certificates \
    && rm -rf /var/lib/apt/lists/* \
    && mkdir -p /workspace /run/workspace-seed /run/sandbox-broker \
    && touch /sandbox-worker \
    && rmdir /tmp \
    && ln -s /workspace/.tmp /tmp
COPY --from=sandbox-node /usr/local/bin/node /usr/local/bin/node
COPY --from=sandbox-node /usr/local/lib/node_modules /usr/local/lib/node_modules
RUN ln -s ../lib/node_modules/npm/bin/npm-cli.js /usr/local/bin/npm \
    && ln -s ../lib/node_modules/npm/bin/npx-cli.js /usr/local/bin/npx \
    && ln -s /usr/bin/lua5.4 /usr/local/bin/lua

# A separate kernel gives guest root full administration rights without host
# capabilities. The shipped template is immutable; every execution uses COW.
FROM sandbox-runtime AS sandbox-vm-guest
RUN mkdir -p /workspace/.tmp && chmod 1777 /workspace/.tmp \
    && apt-get update \
    && architecture=$(dpkg --print-architecture) \
    && apt-get install -y --no-install-recommends linux-image-${architecture} initramfs-tools e2fsprogs kmod sudo busybox-static \
    && rm -rf /var/lib/apt/lists/* \
    && mkdir -p /vm-assets /dev/pts /proc /sys /root \
    && cp /boot/vmlinuz-* /vm-assets/vmlinuz \
    && cp /boot/initrd.img-* /vm-assets/initrd \
    && rm -f /boot/*
COPY --from=builder2 /build/new-api /sandbox-worker
COPY scripts/sandbox-vm-init.sh /sandbox-init
RUN chmod 0755 /sandbox-init /sandbox-worker

FROM debian:bookworm-slim@sha256:f06537653ac770703bc45b4b113475bd402f451e85223f0f2837acbf89ab020a AS sandbox-vm-assets
RUN apt-get update && apt-get install -y --no-install-recommends e2fsprogs && rm -rf /var/lib/apt/lists/*
COPY --from=sandbox-vm-guest / /guest-root/
RUN mkdir -p /vm \
    && mv /guest-root/vm-assets/* /vm/ \
    && truncate -s 6G /vm/rootfs.raw \
    && mkfs.ext4 -q -F -m 0 -d /guest-root /vm/rootfs.raw \
    && e2fsck -fy /vm/rootfs.raw \
    && resize2fs -M /vm/rootfs.raw \
    && blocks=$(dumpe2fs -h /vm/rootfs.raw 2>/dev/null | awk '/^Block count:/ {print $3}') \
    && blocksize=$(dumpe2fs -h /vm/rootfs.raw 2>/dev/null | awk '/^Block size:/ {print $3}') \
    && truncate -s $((blocks * blocksize)) /vm/rootfs.raw

FROM debian:bookworm-slim@sha256:f06537653ac770703bc45b4b113475bd402f451e85223f0f2837acbf89ab020a AS sandbox-isolator
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl xz-utils build-essential meson ninja-build pkg-config libcap-dev \
    && curl -fsSL https://github.com/containers/bubblewrap/releases/download/v0.12.0/bubblewrap-0.12.0.tar.xz -o /tmp/bubblewrap.tar.xz \
    && echo '9760d007363e3abba7c747489910f9f82d9fca53ba3bd3282e396fa3c97a3314  /tmp/bubblewrap.tar.xz' | sha256sum -c - \
    && tar -xJf /tmp/bubblewrap.tar.xz -C /tmp \
    && meson setup /tmp/bubblewrap-build /tmp/bubblewrap-0.12.0 --prefix=/usr -Dman=disabled -Dtests=false -Dselinux=disabled -Dbash_completion=disabled -Dzsh_completion=disabled \
    && ninja -C /tmp/bubblewrap-build

FROM debian:bookworm-slim@sha256:f06537653ac770703bc45b4b113475bd402f451e85223f0f2837acbf89ab020a
ENV GODEBUG=tlsrsakex=1,x509sha1=1,tls10server=1,x509negativeserial=1

RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates tzdata libasan8 libcap2 wget curl ffmpeg poppler-utils python3 python3-pip python3-venv php-cli tor qemu-system-x86 qemu-system-arm qemu-utils netcat-openbsd iproute2 \
    && pip3 install --no-cache-dir --break-system-packages modal \
    && rm -rf /var/lib/apt/lists/* \
    && update-ca-certificates \
    && mkdir -p /data/uploads/videos/watermark /app/logs \
    && chown -R 10001:10001 /data /app/logs

COPY --from=builder2 /build/new-api /
COPY --from=sandbox-runtime / /opt/playground-runtime/
COPY --from=sandbox-isolator /tmp/bubblewrap-build/bwrap /usr/bin/bwrap
COPY --from=sandbox-vm-assets /vm /opt/playground-vm/
COPY --from=builder2 /build/worker/binaries /worker/binaries
COPY --from=builder2 /build/worker/binaries /data/worker/binaries
COPY LICENSE NOTICE THIRD-PARTY-LICENSES.md /licenses/
RUN rm /opt/playground-runtime/sandbox-worker \
    && ln /new-api /opt/playground-runtime/sandbox-worker \
    && chown -R 10001:10001 /data /app/logs
EXPOSE 3000
WORKDIR /data
# The process starts as root only long enough to give /data (a bind mount keeps
# its host ownership) back to 10001:10001 and then drops to that unprivileged
# account before initializing anything. See service.PrepareRuntimeDataOwnership.
ENTRYPOINT ["/new-api"]
