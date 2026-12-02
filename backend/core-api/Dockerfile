# Build Stage
FROM golang:1.24-alpine AS builder

WORKDIR /app

# Install git for go mod download
RUN apk add --no-cache git

COPY go.mod go.sum ./
RUN go mod download

COPY . .

# Build the binary
RUN CGO_ENABLED=0 GOOS=linux go build -o core-api ./cmd/server
# Loads a country's areas: docker exec <container> ./geo-import -country GH -all
RUN CGO_ENABLED=0 GOOS=linux go build -o geo-import ./cmd/geo-import
# Go-live administration: first admin, passwords, demo-data removal
RUN CGO_ENABLED=0 GOOS=linux go build -o nsp-admin ./cmd/nsp-admin

# Run Stage
FROM alpine:latest

WORKDIR /root/

COPY --from=builder /app/core-api .
COPY --from=builder /app/geo-import /usr/local/bin/geo-import
COPY --from=builder /app/nsp-admin /usr/local/bin/nsp-admin

EXPOSE 8084

CMD ["./core-api"]
