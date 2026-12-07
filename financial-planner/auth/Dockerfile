FROM golang:1.27-alpine AS builder
WORKDIR /src/auth
COPY go.mod go.sum ./
RUN go mod download
COPY . ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/auth ./cmd/auth
FROM alpine:3.24
RUN apk add --no-cache ca-certificates && addgroup -S app && adduser -S -G app app
WORKDIR /app
COPY --from=builder /out/auth ./auth
USER app
EXPOSE 50052
ENTRYPOINT ["/app/auth"]
