FROM golang:alpine AS builder

WORKDIR /app

ENV GOTOOLCHAIN=auto

RUN apk add --no-cache git

# Copy workspace files
COPY go.work go.work.sum* ./
COPY packages/shared/go.mod packages/shared/go.sum* ./packages/shared/
COPY services/api/go.mod services/api/go.sum* ./services/api/
COPY services/connector/go.mod services/connector/go.sum* ./services/connector/
COPY services/media/go.mod services/media/go.sum* ./services/media/
COPY services/publishing/go.mod services/publishing/go.sum* ./services/publishing/
COPY services/bot/go.mod services/bot/go.sum* ./services/bot/
COPY services/conversation/go.mod services/conversation/go.sum* ./services/conversation/
COPY test/go.mod test/go.sum* ./test/

RUN go mod download

COPY packages/shared ./packages/shared
COPY services/media ./services/media

WORKDIR /app/services/media
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /app/bin/media ./cmd/media

# Alpine with ffmpeg/ffprobe for video posters and probing (design section 5); the Go binary is static and images
# are decoded in pure Go. Alpine instead of the design's Debian slim: measured locally about 200 MB unpacked
# (58 MB gzipped) instead of about 730 MB.
FROM alpine:3.21

RUN apk add --no-cache ffmpeg ca-certificates tzdata \
    && adduser -D -H -u 10002 -s /sbin/nologin media

WORKDIR /app

COPY --from=builder /app/bin/media .

USER media

# gRPC (internal only) and the health endpoint.
EXPOSE 50052 8092

ENV MEDIA_GRPC_ADDR=0.0.0.0:50052 \
    MEDIA_HEALTH_ADDR=0.0.0.0:8092 \
    MEDIA_TEMP_DIR=/tmp

HEALTHCHECK --interval=10s --timeout=3s --retries=15 CMD ["./media", "healthcheck"]

CMD ["./media"]
