FROM golang:1.25-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -o emby-relay .

FROM alpine:latest
WORKDIR /app
COPY --from=builder /app/emby-relay .
CMD ["./emby-relay"]
