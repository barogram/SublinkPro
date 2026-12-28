# syntax=docker/dockerfile:1

# Assumes build/ contains prebuilt slprobe Linux binaries for each target arch.

FROM alpine:latest

ARG TARGETARCH

WORKDIR /app

RUN apk add --no-cache ca-certificates

RUN --mount=type=bind,source=build,target=/tmp/build \
    arch="${TARGETARCH:-$(uname -m)}" && \
    case "$arch" in \
      amd64|x86_64) binary_arch="amd64" ;; \
      arm64|aarch64) binary_arch="arm64" ;; \
      *) echo "unsupported slprobe architecture: $arch" >&2; exit 1 ;; \
    esac && \
    cp "/tmp/build/slprobe-linux-${binary_arch}" /app/slprobe && \
    chmod +x /app/slprobe

ENTRYPOINT ["/app/slprobe"]
