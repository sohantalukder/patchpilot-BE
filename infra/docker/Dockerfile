# syntax=docker/dockerfile:1
# One production image per Go binary (P1 slice 4b). Build from the repo root:
#   docker buildx build -f infra/docker/Dockerfile --build-arg BINARY=customer-api --build-arg PORT=8080 .
# The runtime image is distroless: no shell, no package manager, non-root user.
# Run it with a read-only root filesystem and all capabilities dropped.

ARG GO_IMAGE=golang:1.27.5@sha256:3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a
ARG RUNTIME_IMAGE=gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5

FROM ${GO_IMAGE} AS build
ARG BINARY
ENV GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=linux
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
RUN test -n "${BINARY}" && test -f "cmd/${BINARY}/main.go" || { echo "BINARY must name a directory in cmd/"; exit 1; }
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath -ldflags="-s -w -buildid=" -o /out/app "./cmd/${BINARY}"

FROM ${RUNTIME_IMAGE}
ARG BINARY
ARG PORT=8080
LABEL org.opencontainers.image.title="patchpilot-${BINARY}" \
      org.opencontainers.image.source="https://github.com/sohantalukder/patchpilot-BE"
# Containers must listen on all interfaces; the binaries default to loopback.
ENV HTTP_ADDR=":${PORT}"
COPY --from=build /out/app /app
USER 65532:65532
EXPOSE ${PORT}
ENTRYPOINT ["/app"]
