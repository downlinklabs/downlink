FROM --platform=$BUILDPLATFORM golang:1.26 AS builder
ARG TARGETOS
ARG TARGETARCH

WORKDIR /workspace

COPY go.work go.work
COPY go.work.sum go.work.sum
COPY operator/go.mod operator/go.mod
COPY operator/go.sum operator/go.sum
COPY api/go.mod api/go.mod
COPY api/go.sum api/go.sum
COPY fetcher/go.mod fetcher/go.mod
COPY fetcher/go.sum fetcher/go.sum

RUN go work sync && go mod download

COPY operator/ operator/
COPY fetcher/ fetcher/

RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH} \
    go build -a -o bin/downlink-fetcher ./fetcher/cmd/main.go

FROM alpine:3.21
RUN apk add --no-cache git ca-certificates
COPY --from=builder /workspace/bin/downlink-fetcher /downlink-fetcher
USER 65532:65532

ENTRYPOINT ["/downlink-fetcher"]
