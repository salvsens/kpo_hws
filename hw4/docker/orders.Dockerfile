FROM golang:1.26-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0

COPY go.mod go.sum ./
RUN go mod download
COPY internal ./internal
COPY cmd/orders ./cmd/orders
RUN go build -trimpath -o /out/orders ./cmd/orders

FROM alpine:3.23
COPY --from=build /out/orders /usr/local/bin/orders

USER 65532:65532
EXPOSE 8082
HEALTHCHECK --interval=2s --timeout=2s --retries=15 \
  CMD wget -q -O /dev/null http://127.0.0.1:8082/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/orders"]
