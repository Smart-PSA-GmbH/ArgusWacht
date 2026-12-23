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

FROM alpine:3.23
LABEL org.opencontainers.image.title="ArgusWacht" \
      org.opencontainers.image.vendor="Smart PSA GmbH" \
      org.opencontainers.image.licenses="MIT"

# A fresh named volume inherits the ownership of this directory.
RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S -g 10001 arguswacht \
    && adduser -S -D -H -u 10001 -G arguswacht -h /var/lib/arguswacht arguswacht \
    && mkdir -p /var/lib/arguswacht \
    && chown 10001:10001 /var/lib/arguswacht \
    && chmod 0700 /var/lib/arguswacht
COPY --from=build --chmod=0555 /out/arguswacht /usr/local/bin/arguswacht
COPY --chmod=0444 LICENSE docs/licenses/go-qrcode.txt /usr/share/licenses/arguswacht/

WORKDIR /var/lib/arguswacht
USER 10001:10001
EXPOSE 8788/tcp 9443/tcp 9643/tcp
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
    CMD ["/usr/local/bin/arguswacht", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/arguswacht"]
CMD ["container"]
