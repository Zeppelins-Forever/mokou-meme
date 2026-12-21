# syntax=docker/dockerfile:1
#
# mokou-meme container image.
#
# Build for this machine:   docker build -t zeppelinsforever/mokou-meme:latest .
# Build and push for amd64 + arm64 (see docs/SETUP.md, "Publish the image"):
#   docker buildx build --platform linux/amd64,linux/arm64 \
#     -t zeppelinsforever/mokou-meme:0.3.0 -t zeppelinsforever/mokou-meme:latest --push .

# ---- build stage: compile a static Go binary ----
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/mokou-meme ./cmd/mokou-meme

# ---- runtime stage: small Alpine image ----
FROM alpine:3.22
ARG VERSION=dev
LABEL org.opencontainers.image.title="mokou-meme" \
      org.opencontainers.image.description="Self-hosted reaction image finder" \
      org.opencontainers.image.version="${VERSION}"

# The runtime stage runs no commands, so images for other CPU types
# (arm64 for a Raspberry Pi or Apple silicon) build without emulation.
# Alpine already ships the CA certificates needed for HTTPS to Danbooru;
# time zone data is compiled into the binary; and the binary itself switches
# to PUID:PGID when started as root.
COPY --from=build --chmod=755 /out/mokou-meme /usr/local/bin/mokou-meme

# Defaults for the container. Everything else is set in compose.yaml / .env.
ENV MOKOU_ROOT=/data \
    MOKOU_LISTEN=0.0.0.0:8017 \
    MOKOU_AUTOINIT=1 \
    MOKOU_IN_DOCKER=1 \
    PUID=1000 \
    PGID=1000 \
    TZ=UTC

VOLUME ["/data"]
EXPOSE 8017
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
    CMD ["mokou-meme", "healthcheck"]
ENTRYPOINT ["mokou-meme"]
CMD ["serve"]
