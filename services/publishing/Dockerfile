# Publishing service (DDD separation plan, phase 3): publishing-http (API) and publishing-worker (dispatcher and result
# consumer) on the service's own database. Build context is the repository root.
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
COPY services/publishing ./services/publishing

WORKDIR /app/services/publishing
RUN sh scripts/build-binaries.sh /app/bin

FROM alpine:latest

WORKDIR /app

RUN apk add --no-cache ca-certificates tzdata

COPY --from=builder /app/bin/publishing-http .
COPY --from=builder /app/bin/publishing-worker .
COPY services/publishing/config ./config

EXPOSE 8080

CMD ["./publishing-http"]
