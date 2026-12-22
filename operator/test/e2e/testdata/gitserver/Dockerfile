FROM golang:1.26 AS builder
WORKDIR /src
COPY main.go .
RUN CGO_ENABLED=0 go build -o /gitserver main.go

FROM alpine:3.21
RUN apk add --no-cache git git-daemon && mkdir -p /srv/git && chown 65532:65532 /srv/git
COPY --from=builder /gitserver /gitserver
COPY seed.sh /seed.sh
USER 65532:65532
ENV HOME=/tmp
ENTRYPOINT ["/gitserver"]
