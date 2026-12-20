# Conversation service (DDD separation plan, phase 5): conversation-worker keeps the projections on hexta_conversation.
# Build context is the repository root.
FROM golang:alpine AS builder

WORKDIR /app

ENV GOTOOLCHAIN=auto

RUN apk add --no-cache git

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
COPY services/conversation ./services/conversation

WORKDIR /app/services/conversation
RUN sh scripts/build-binaries.sh /app/bin

FROM alpine:latest

WORKDIR /app

RUN apk add --no-cache ca-certificates tzdata

COPY --from=builder /app/bin/conversation-worker .


CMD ["./conversation-worker"]
