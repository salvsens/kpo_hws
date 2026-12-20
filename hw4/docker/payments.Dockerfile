FROM golang:1.26-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0

COPY go.mod go.sum ./
RUN go mod download
COPY internal ./internal
COPY cmd/payments ./cmd/payments
RUN go build -trimpath -o /out/payments ./cmd/payments

FROM alpine:3.23
COPY --from=build /out/payments /usr/local/bin/payments

USER 65532:65532
EXPOSE 8081
HEALTHCHECK --interval=2s --timeout=2s --retries=15 \
  CMD wget -q -O /dev/null http://127.0.0.1:8081/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/payments"]
