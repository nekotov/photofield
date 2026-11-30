# Build stage
FROM golang:1.27-trixie AS builder

ARG LDFLAGS=""

WORKDIR /src

# Build with bind mount (no COPY needed)
RUN \
  --mount=type=cache,target=/go/pkg/mod \
  --mount=type=bind,source=.,target=/src \
  set -eou pipefail && \
  CGO_ENABLED=0 \
  go build \
    -ldflags "${LDFLAGS}" \
    -tags embedui,embeddocs,embedgeo \
    -o /build/photofield .

# Runtime stage
FROM debian:trixie-slim

# Runtime dependencies:
# - exiftool: metadata extraction and embedded raw previews
# - ffmpeg: video thumbnails and HEIC/HEIF/MOV/GIF support
# - libjpeg-turbo-progs: fast JPEG decoding via djpeg
# - libwebp-dev: libwebp runtime plus the unversioned .so used by purego
# - lightcraft: HDR bracket merge and preview rendering
RUN apt-get update && \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
        ca-certificates \
        libimage-exiftool-perl \
        ffmpeg \
        libjpeg-turbo-progs \
        libwebp-dev && \
    rm -rf /var/lib/apt/lists/*

# Lightcraft provides the high-quality raw HDR merge and preview renderer.
COPY docker/artcraft.gpg /etc/apt/keyrings/artcraft.gpg
RUN printf '%s\n' \
        'Types: deb' \
        'URIs: https://getartcraft.com/apt' \
        'Suites: stable' \
        'Components: main' \
        'Architectures: amd64 arm64 riscv64' \
        'Signed-By: /etc/apt/keyrings/artcraft.gpg' \
        > /etc/apt/sources.list.d/artcraft.sources && \
    apt-get update && \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends lightcraft && \
    rm -rf /var/lib/apt/lists/*

ENV LIGHTCRAFT_GPU=0

WORKDIR /app

COPY --from=builder /build/photofield ./photofield

RUN mkdir ./data && touch ./data/configuration.yaml

EXPOSE 8080
ENV PHOTOFIELD_DATA_DIR=/app/data
WORKDIR /app/photos
ENTRYPOINT ["/app/photofield"]
