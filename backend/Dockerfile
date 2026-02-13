# Build stage
# NOTE: Docker build context는 프로젝트 루트여야 합니다.
#   docker build -t api-server -f backend/Dockerfile .
FROM golang:1.25-alpine AS builder

WORKDIR /app

# Install dependencies
RUN apk add --no-cache git

# Copy go mod files (backend/ 하위)
COPY backend/go.mod backend/go.sum ./
RUN go mod download

# Copy source code
COPY backend/ .

# Build the application
RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o api-server ./cmd/api-server

# Copy agent definitions from project root
WORKDIR /agents
COPY agents/ .

# Copy skills definitions from project root
WORKDIR /skills
COPY skills/ .

# Final stage
FROM alpine:3.19

WORKDIR /app

# Install ca-certificates for HTTPS
RUN apk --no-cache add ca-certificates tzdata

# Copy the binary
COPY --from=builder /app/api-server .
COPY --from=builder /app/config ./config
COPY --from=builder /app/internal/database/migrations ./internal/database/migrations

# Copy agent definitions (agents/ 디렉토리를 이미지에 포함)
COPY --from=builder /agents ./agents

# Copy skills definitions (skills/ 디렉토리를 이미지에 포함)
COPY --from=builder /skills ./skills

# Create non-root user
RUN adduser -D -g '' appuser
USER appuser

# Expose port
EXPOSE 8080

# Health check
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget --no-verbose --tries=1 --spider http://localhost:8080/health || exit 1

# Run the application
CMD ["./api-server"]
