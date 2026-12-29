# syntax=docker/dockerfile:1
# Builds three static binaries (api, migrate, admin) into a distroless image.
#   docker build -t travelbuddy-api --build-arg VERSION=0.1.0 --build-arg COMMIT=$(git rev-parse --short HEAD) .

FROM golang:1.26 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download && go mod verify
COPY . .
ARG VERSION=dev
ARG COMMIT=unknown
ENV CGO_ENABLED=0 GOOS=linux
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    LDFLAGS="-s -w -X travelbuddy/api/internal/platform/buildinfo.Version=${VERSION} -X travelbuddy/api/internal/platform/buildinfo.Commit=${COMMIT}" && \
    go build -trimpath -ldflags "$LDFLAGS" -o /out/api ./cmd/api && \
    go build -trimpath -ldflags "$LDFLAGS" -o /out/migrate ./cmd/migrate && \
    go build -trimpath -ldflags "$LDFLAGS" -o /out/admin ./cmd/admin

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/api /out/migrate /out/admin /usr/local/bin/
USER nonroot:nonroot
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=4s --start-period=20s --retries=3 CMD ["/usr/local/bin/api", "-healthcheck"]
ENTRYPOINT ["/usr/local/bin/api"]
