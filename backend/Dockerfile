# Multi-stage Docker build for Cave à Vin (Pure Go + SQLite binary)

# Stage 1: Build binary
FROM golang:1.27-alpine AS builder

WORKDIR /src

# Install build essentials and certs
RUN apk add --no-cache ca-certificates git

# Cache dependencies
COPY go.mod go.sum ./
RUN go mod download

# Copy source code
COPY . .

# Build statically linked binary (pure Go with modernc sqlite, no CGO required)
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /src/bin/caveavin ./cmd/server/main.go

# Stage 2: Minimal runtime image
FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata

WORKDIR /app

# Copy binary from builder
COPY --from=builder /src/bin/caveavin /app/caveavin

# Create data directory
RUN mkdir -p /app/data

EXPOSE 8080

VOLUME ["/app/data"]

ENTRYPOINT ["/app/caveavin", "-port=8080", "-db=/app/data/caveavin.db"]
