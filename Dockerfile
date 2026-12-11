# syntax=docker/dockerfile:1@sha256:572cebbc2b15e6f84c077742952674889cb63cd5e9b80abdffcbe587b6f19183

FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS build
ENV GOTELEMETRY=off
ARG TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} go build \
    -trimpath \
    -ldflags="-s -w -X main.version=${VERSION}" \
    -o /forseti ./cmd/forseti

FROM scratch
LABEL org.opencontainers.image.title="forseti" \
      org.opencontainers.image.description="Declarative GitOps controller and sync tool for Pi-hole v6" \
      org.opencontainers.image.source="https://github.com/st0o0/forseti" \
      org.opencontainers.image.documentation="https://github.com/st0o0/forseti#readme" \
      org.opencontainers.image.licenses="MIT"
COPY --from=build /forseti /forseti
COPY LICENSE /

USER 65534:65534

EXPOSE 9099

HEALTHCHECK --interval=30s --timeout=10s \
           --start-period=30s --retries=3 \
  CMD ["/forseti", "healthcheck", "--config", "/config/forseti.yml"]

ENTRYPOINT ["/forseti"]
