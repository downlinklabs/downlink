FROM --platform=$BUILDPLATFORM golang:1.26 AS builder
ARG TARGETOS
ARG TARGETARCH

WORKDIR /workspace

# Copy workspace and module manifests first to cache dependency downloads.
COPY go.work go.work
COPY go.work.sum go.work.sum
COPY operator/go.mod operator/go.mod
COPY operator/go.sum operator/go.sum
COPY api/go.mod api/go.mod
COPY api/go.sum api/go.sum
COPY fetcher/go.mod fetcher/go.mod
COPY fetcher/go.sum fetcher/go.sum

RUN go work sync && go mod download

# Copy source.
COPY operator/ operator/
COPY api/ api/

RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH} \
    go build -a -o bin/api ./api/cmd/main.go

FROM gcr.io/distroless/static:nonroot
WORKDIR /
COPY --from=builder /workspace/bin/api /api
USER 65532:65532

ENTRYPOINT ["/api"]
