FROM golang:1.26.5-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0

COPY go.mod ./
COPY internal ./internal
COPY cmd/analyze ./cmd/analyze
RUN go build -trimpath -o /out/analyze ./cmd/analyze

FROM alpine:3.23
COPY --from=build /out/analyze /usr/local/bin/analyze
RUN mkdir -p /data/analyze && chown 65532:65532 /data/analyze

USER 65532:65532
EXPOSE 8082
HEALTHCHECK --interval=2s --timeout=2s --retries=10 \
  CMD wget -q -O /dev/null http://127.0.0.1:8082/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/analyze"]
