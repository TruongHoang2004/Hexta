# BUILD_MODE=source (default) compiles the binaries in the image. CI passes BUILD_MODE=prebuilt with the binaries
# compiled on the runner (Go build cache restored by setup-go) in dist/api, which skips the in-image compile.
ARG BUILD_MODE=source

FROM golang:alpine AS builder

WORKDIR /app

ENV GOTOOLCHAIN=auto

# Install build dependencies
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

# Download dependencies
RUN go mod download

# Copy source code
COPY packages/shared ./packages/shared
COPY services/api ./services/api

# Build the api service
WORKDIR /app/services/api
RUN sh scripts/build-binaries.sh /app/bin

FROM scratch AS binaries-source
COPY --from=builder /app/bin/ /app/bin/

FROM scratch AS binaries-prebuilt
COPY dist/api/ /app/bin/

FROM binaries-${BUILD_MODE} AS binaries

FROM alpine:latest

WORKDIR /app

RUN apk add --no-cache ca-certificates tzdata

COPY --from=binaries /app/bin/api .
COPY --from=binaries /app/bin/platform-operator .
# Kafka consumer for ingress, outbound results and conversation changes; run with command ./ingress.
COPY --from=binaries /app/bin/ingress .
# Conversation write side; the public API forwards claim/assign/handoff/reply routes here. Run with ./messaging-command.
COPY --from=binaries /app/bin/messaging-command .
# Operator CLI: enqueue all AI knowledge sources after an embedding model switch (services/ai/README.md).
COPY --from=binaries /app/bin/knowledge-resync .
COPY --from=binaries /app/bin/channel-events-backfill .
COPY --from=binaries /app/bin/bot-events-backfill .
COPY --from=binaries /app/bin/connection-events-backfill .
# Bot runtime worker (agent conversation P8): agent event consumer; run with ./bot-worker.
COPY --from=binaries /app/bin/bot-worker .
# Publishing scheduler and result consumer; run with ./publishing-worker.
COPY --from=binaries /app/bin/publishing-worker .
# Tenant statistics rollup (EPIC-012): reads conversation tables, writes only stats_*; run with ./stats-worker.
COPY --from=binaries /app/bin/stats-worker .
COPY services/api/config ./config

EXPOSE 8080

CMD ["./api"]
