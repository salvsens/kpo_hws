FROM golang:1.26.5-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0

COPY go.mod ./
COPY internal ./internal
COPY cmd/store ./cmd/store
RUN go build -trimpath -o /out/store ./cmd/store

FROM alpine:3.23
COPY --from=build /out/store /usr/local/bin/store
RUN mkdir -p /data/store && chown 65532:65532 /data/store

USER 65532:65532
EXPOSE 8081
HEALTHCHECK --interval=2s --timeout=2s --retries=10 \
  CMD wget -q -O /dev/null http://127.0.0.1:8081/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/store"]
