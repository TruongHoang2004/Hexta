# AI service contract generation

Run from the repository root. Checked-in bindings allow ordinary builds without code generation. Never hand-edit generated files.

Python uses the locked grpcio-tools in `services/ai/uv.lock`:

```sh
(cd services/ai && uv sync --frozen)
services/ai/.venv/bin/python -m grpc_tools.protoc -I proto --python_out=services/ai/generated --grpc_python_out=services/ai/generated proto/hexta/ai/v1/service.proto
```

Go generation used protoc 34.1, protoc-gen-go v1.36.11 and protoc-gen-go-grpc 1.6.1. Install these Go plugins if regeneration is needed:

```sh
go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.11
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.1
PATH="$(go env GOPATH)/bin:$PATH" protoc -I proto --go_out=services/api --go_opt=module=github.com/TruongHoang2004/Hexta/services/api --go-grpc_out=services/api --go-grpc_opt=module=github.com/TruongHoang2004/Hexta/services/api proto/hexta/ai/v1/service.proto
```

Add compatible fields with new field numbers; reserve removed names/numbers. Introduce a new package version for breaking changes. The v1 contract supports candidate routing: additive request fields carry authorized history/facts/constraints and an explicit generation opt-in; Run carries provider/model/confidence/input-output usage and an estimated-usage flag. Existing field numbers and RPC signatures are unchanged. Old callers default to no generation. Python/Go bindings must be regenerated together.

2026-11-26 additive changes: `StartRunRequest.allow_knowledge_answer` (12) opts into knowledge-grounded generated answers; `Run` fields 20–28 (`candidate_kind`, `cited_source_ids`, `needs_human`, `handoff_reason`, `requires_review`, `router`, `router_model`, `route_probability`, `router_fallback_reason`) and the `UpsertKnowledge` / `DeleteKnowledge` RPCs. Existing tags and RPCs are unchanged; old callers never receive generated answers.

2026-12-06 additive change (tenant bot customization P4): `StartRunRequest.disabled_tools` (13) names live tools the
bot's playbook turns off; Python does not offer them and Go refuses calls to them. Empty (old callers) offers every tool.

2026-12-06 additive changes (tenant bot customization P5): `KnowledgeDocument.tags` (7) carries a source's knowledge tag
keys (lower case, single spaces; ≤ 10) and `StartRunRequest.knowledge_tags` (14) the bot's scope (≤ 20). Empty values
(old callers) mean untagged sources and all knowledge.

2026-12-02 additive change: `ConversationMessage.id` (3) carries the message id (UUIDv7) of each history item, and
`history` holds the whole session (the turn) up to Go's caps (400 messages, 200000 characters). The AI service keys its
session summary cache by tenant, `turn_id` and these ids (design `2026-12-02_ai-session-context-cache`). Older callers
send no ids and get no cache reuse; the field numbers and RPCs are unchanged.

2026-12-03 additive change (agent conversation P8b): `callback.proto` adds `AIRunCallbackService.NotifyRunCompleted`
(`tenant_id`, `run_id`, terminal `status`), served by Go (messaging-command) and called by Python when a durable run
ends. Generate it with the same pins, next to `service.proto`:

```sh
services/ai/.venv/bin/python -m grpc_tools.protoc -I proto --python_out=services/ai/generated --grpc_python_out=services/ai/generated proto/hexta/ai/v1/callback.proto
PATH="$(go env GOPATH)/bin:$PATH" protoc -I proto --go_out=services/api --go_opt=module=github.com/TruongHoang2004/Hexta/services/api --go-grpc_out=services/api --go-grpc_opt=module=github.com/TruongHoang2004/Hexta/services/api proto/hexta/ai/v1/callback.proto
```

2026-12-04 additive change (live bot tools): `tools.proto` adds `AIToolService.ExecuteTool` (`tenant_id`, `run_id`,
`tool`, `arguments_json` → bounded `ToolRecord`s with `id`, `title`, `text`, `attributes`, plus `truncated`), served by Go
(messaging-command, next to the callback, same token) and called by Python during a durable run's answer step. Go
authorizes each call against the run (a waiting act-mode bot decision of an active tenant) and scopes order data to the
run's conversation thread. Generate it like the callback:

```sh
services/ai/.venv/bin/python -m grpc_tools.protoc -I proto --python_out=services/ai/generated --grpc_python_out=services/ai/generated proto/hexta/ai/v1/tools.proto
PATH="$(go env GOPATH)/bin:$PATH" protoc -I proto --go_out=services/api --go_opt=module=github.com/TruongHoang2004/Hexta/services/api --go-grpc_out=services/api --go-grpc_opt=module=github.com/TruongHoang2004/Hexta/services/api proto/hexta/ai/v1/tools.proto
```

2026-12-06 additive change (tenant bot customization P2, owner decision B1): `Run.customer_intent` (29) carries the
router's reading of what the customer wants (`purchase`, `after_sales`, `information`, or empty when unsure). Go
validates it and only uses it to label the conversation (`messaging_turns.customer_intent`) and for playbook rules.
Older AI services leave it empty. Regenerated `service.proto` bindings with the pins above.

2026-12-20 additive change (tenant statistics, EPIC-012): `Run.cached_input_tokens` (30) carries the part of
`input_tokens` the provider served from its prompt cache (0 when none or unknown). Go stores `input_tokens`,
`output_tokens` and this field on the reply proposal for the statistics page; no decision reads them. Older AI services
leave it 0. Regenerated `service.proto` bindings with the pins above.

## Media service contract (`hexta/media/v1`)

`proto/hexta/media/v1/service.proto` is the internal media gRPC contract (design:
`agentic-memory/designs/2026-12-01_media-service_design.md`). Its Go bindings are checked in under
`packages/shared/gen/go/media/v1` (package `mediav1`), next to the identity bindings, so the media service, the API and
the connector import one binding set; the AI bindings stay API-internal because only the API calls the AI service.
There are no Python bindings. Generate with the same protoc 34.1 / protoc-gen-go v1.36.11 / protoc-gen-go-grpc 1.6.1
pins as above:

```sh
PATH="$(go env GOPATH)/bin:$PATH" protoc -I proto --go_out=packages/shared --go_opt=module=github.com/TruongHoang2004/Hexta/packages/shared --go-grpc_out=packages/shared --go-grpc_opt=module=github.com/TruongHoang2004/Hexta/packages/shared proto/hexta/media/v1/service.proto
```

## Messaging write contract (`hexta/messaging/v1`)

`proto/hexta/messaging/v1/write.proto` is the internal gRPC endpoint of `messaging-command`, the only process that
writes the conversation tables. The ingress worker calls `ApplyInbound` and `ApplySendResult` with the Kafka event
payload (JSON, defined in `packages/shared/events`, so the event contract keeps one source of truth), and the public API
calls `CancelPendingIntents` and `RealignTurns` after a settings change. Every call carries the shared internal bearer
token (`messaging.write_token`). Its Go bindings are API-internal, in `services/api/internal/infrastructure/messaging/rpc`;
there are no Python bindings. Generate with the same pins as above:

```sh
PATH="$(go env GOPATH)/bin:$PATH" protoc -I proto --go_out=services/api --go_opt=module=github.com/TruongHoang2004/Hexta/services/api --go-grpc_out=services/api --go-grpc_opt=module=github.com/TruongHoang2004/Hexta/services/api proto/hexta/messaging/v1/write.proto
```
