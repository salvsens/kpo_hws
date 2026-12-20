FROM golang:1.26-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0

COPY go.mod go.sum ./
RUN go mod download
COPY internal ./internal
COPY cmd/gateway ./cmd/gateway
RUN go build -trimpath -o /out/gateway ./cmd/gateway

FROM alpine:3.23
COPY --from=build /out/gateway /usr/local/bin/gateway
COPY docs/openapi.yaml /etc/vyshmarket/openapi.yaml

ENV OPENAPI_PATH=/etc/vyshmarket/openapi.yaml
USER 65532:65532
EXPOSE 8080
HEALTHCHECK --interval=2s --timeout=2s --retries=15 \
  CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/gateway"]
