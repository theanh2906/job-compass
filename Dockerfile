# syntax=docker/dockerfile:1

# Stage 1: Build static Go job-compass binary (web/ assets are embedded via go:embed)
FROM golang:1.22-alpine AS builder
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/job-compass ./cmd/job-compass

# Stage 2: Minimal Alpine runtime (~18MB single binary)
FROM alpine:3.20 AS runner
RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S -g 10001 jc \
    && adduser -S -u 10001 -G jc jc \
    && mkdir -p /data /app \
    && chown -R jc:jc /data /app

WORKDIR /app
COPY --from=builder /out/job-compass /usr/local/bin/job-compass

USER jc
EXPOSE 4280
ENV PORT=4280
ENV JC_SQLITE_FILE=/data/job_compass.db
VOLUME ["/data"]

HEALTHCHECK --interval=15s --timeout=3s --start-period=5s --retries=3 \
  CMD wget -qO- http://127.0.0.1:4280/api/v1/health >/dev/null || exit 1

ENTRYPOINT ["/usr/local/bin/job-compass"]
