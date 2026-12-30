# syntax=docker/dockerfile:1
# Copyright (c) 2026 Smart PSA GmbH
# SPDX-License-Identifier: MIT

FROM --platform=$BUILDPLATFORM golang:1.26-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify

COPY *.go VERSION ./
COPY setupui/ ./setupui/
COPY internal/ ./internal/
COPY examples/ ./examples/
ARG TARGETOS
ARG TARGETARCH
ARG REVISION=local
RUN --network=none --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" \
    go build -mod=readonly -trimpath -buildvcs=false -ldflags="-s -w -X main.revision=${REVISION}" -o /out/arguswacht .

FROM debian:bookworm-slim
LABEL org.opencontainers.image.title="ArgusWacht" \
      org.opencontainers.image.vendor="Smart PSA GmbH" \
      org.opencontainers.image.licenses="MIT"

# The Linux GPU worker needs glibc's dynamic loader. The ICD loader alone
# does not grant access to any host device.
RUN apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends ca-certificates tzdata ocl-icd-libopencl1 libusb-1.0-0 \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --gid 10001 arguswacht \
    && useradd --no-log-init --no-create-home --uid 10001 --gid 10001 --home-dir /var/lib/arguswacht --shell /usr/sbin/nologin arguswacht \
    && mkdir -p /var/lib/arguswacht \
    && chown 10001:10001 /var/lib/arguswacht \
    && chmod 0700 /var/lib/arguswacht
COPY --from=build --chmod=0555 /out/arguswacht /usr/local/bin/arguswacht
COPY --chmod=0444 LICENSE docs/licenses/go-qrcode.txt docs/licenses/purego.txt /usr/share/licenses/arguswacht/
COPY --chmod=0444 internal/ipcountry/NOTICE.txt /usr/share/licenses/arguswacht/ipcountry.txt
COPY --chmod=0444 internal/ipasn/NOTICE.txt /usr/share/licenses/arguswacht/ipasn.txt

WORKDIR /var/lib/arguswacht
USER 10001:10001
EXPOSE 8788/tcp 9443/tcp 9643/tcp
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
    CMD ["/usr/local/bin/arguswacht", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/arguswacht"]
CMD ["container"]
