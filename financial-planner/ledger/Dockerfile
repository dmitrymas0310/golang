FROM golang:1.27-alpine AS builder

WORKDIR /src/ledger
COPY ledger/go.mod ledger/go.sum ./
RUN go mod download

COPY ledger/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ledger ./cmd/ledger

FROM alpine:3.24 AS runner

RUN apk add --no-cache ca-certificates \
    && addgroup -S app \
    && adduser -S -G app app
WORKDIR /app
COPY --from=builder /out/ledger ./ledger
USER app
EXPOSE 50051
ENTRYPOINT ["/app/ledger"]
