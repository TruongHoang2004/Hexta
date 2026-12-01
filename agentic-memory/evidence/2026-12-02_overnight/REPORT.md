# Overnight run 2026-12-02: media upload, AI auto-reply, whole-session AI context

Plan: [overnight plan](../../plans/2026-12-02_overnight-media-ai-autoreply_plan.md). Everything below ran on the local stack (`./scripts/local.sh --media`):

- Facebook and Telegram were simulated by `test/mockplatform`. Webhooks were signed as in production, and the mock downloaded every outbound media URL.
- The AI ran offline: fake provider, keyword router, hashing embeddings.

No real provider account, paid AI call or production deploy was used.

## Delivery

| Task | PR | Merge | CI |
|---|---|---|---|
| Release of media phase 3 (`sha-cde92bb`) | [#114](https://github.com/TruongHoang2004/Hexta/pull/114) | `f328716` | green |
| T1+T2+T3: local media stack, provider mock, media and bot-reply e2e, api.yaml and Meta fixes | [#115](https://github.com/TruongHoang2004/Hexta/pull/115) | `c0bdc97` | green |
| T3b: whole-session AI context, L1/L2/L3 caches, concurrent workers, adaptive polling | [#116](https://github.com/TruongHoang2004/Hexta/pull/116) | `496f511` | green |
| T4: CORS fix for proxied conversation writes, browser upload CORS, evidence | [#117](https://github.com/TruongHoang2004/Hexta/pull/117) | see GitHub | see GitHub |

## Product bugs found and fixed

1. **Production: media never worked in the API and command processes.**
   - `infrastructure/prod/api.yaml`, which is mounted over `config.yaml`, had no `media:` section. As a result, the Desk would show every attachment as unavailable and staff uploads would return 503.
   - The fix is in #115, with a config test that guards every environment-backed key.
2. **Cross-origin Desk: every conversation write was blocked by the browser.**
   - The API and the `messaging-command` process both set `Access-Control-Allow-Origin`, and the proxy forwarded both values. Browsers reject a doubled header.
   - This broke uploads, claims and sends whenever the Desk and the API are on different origins (local: `:3000` and `:8080`).
   - The fix (this PR) strips the upstream CORS headers in the gateway, with a regression test.
3. **Facebook:** Meta's "upload attachment failure" (100/2018047) and "too large" (100/2018294) errors are now `media_rejected` instead of a generic transport failure (#115).

## Test evidence

**Automated tests: `test/e2e/localstack`**

[e2e-run.txt](e2e-run.txt) records the last run: every scenario PASS. Earlier runs passed twice to three times in a row.

| Scenario | Telegram | Facebook |
|---|---|---|
| Inbound image, video and file, plus the customer avatar | PASS | PASS |
| Staff uploads delivered to the provider (video and PDF match by SHA-256; images are re-encoded) | PASS | PASS |
| Upload limits | PASS | — |
| Provider `media_rejected` shown on the message | PASS | PASS |

Bot replies:

- A script answer is auto-sent.
- A knowledge answer becomes a cited draft that is only sent after staff review.
- "gặp nhân viên" hands the conversation off to staff.
- The automatic AI answer opt-in is refused with 409 below the review bar.

**Other evidence files**

- Data the scenarios observed: [media-e2e.json](media-e2e.json). Provider-side captures: [mock-telegram-messages.json](mock-telegram-messages.json) and [mock-facebook-messages.json](mock-facebook-messages.json). Each outbound attachment is recorded as fetched, with its content type, size and SHA-256.
- **Whole-session context on the live stack.** A 22-message conversation was returned to the bot. The bot drafted a cited answer. The L1 row covers the 9 oldest messages (see [l1-session-summary-row.txt](l1-session-summary-row.txt)), and the newest 12 went to the prompt verbatim.
- **Unit and DB tests.**
  - Go: `-race`, with a disposable pgvector database.
  - Python: all tests, with an Atlas-migrated database.
  - Details are in the session records: [EPIC-008](../../epics/EPIC-008-integrations-deployment/sessions/2026-12-02_media-local-e2e.md) and [EPIC-002](../../epics/EPIC-002-ai-runtime/sessions/2026-12-02_ai-session-context-cache.md).
- **AI benchmark:** [ai-context-bench.md](ai-context-bench.md). It is an offline simulation.

## Screenshots (`screenshots/`)

| File | Shows |
|---|---|
| 01-inbox-list | Desk inbox with Telegram and Facebook conversations, mock avatars, bot and staff states |
| 07-telegram-inbound-media-avatar | Customer photo and video received from Telegram (stored in S3, presigned) |
| 06-facebook-staff-sent-media | Staff-sent photo and video "Đã gửi qua Facebook" |
| 11-composer-attachments | Browser upload: photo and PDF chips "Sẵn sàng" in the composer |
| 02-facebook-media-rejected | Provider refusal: "Chưa gửi: kênh từ chối tệp này" |
| 05-telegram-script-auto-sent | Script answer sent by the bot by itself |
| 04-telegram-ai-draft-cited | AI draft citing the knowledge document, waiting for staff |
| 03-telegram-handoff | Customer asked for a person: conversation waiting for staff |
| 12/13-long-session-* | Long staff conversation returned to the bot; AI draft uses the whole session |
| 08-reply-mode-ai-answers | Reply mode and the AI auto-answer readiness bar (0/30 reviewed, 85% accept rate) |
| 09-knowledge-documents | Knowledge document synced for retrieval |
| 10-mock-provider | Provider mock page (send faults, customer media buttons) |

## NOT_RUN and open items

- **Real Facebook and Telegram delivery.** No accounts were used.
- **Automatic sending of AI-written answers.** It needs a real Jev route, model confidence and 30 staff-reviewed answers. The offline AI marks results as simulated, so this path is covered only by Go DB tests.
- **Live AI provider numbers** (tokens, provider cache hits) need owner-approved paid calls.
- **Production.**
  - `app.hexta.org` still serves a build without the media routes: no attachment routes in its Swagger.
  - The cause of the release `sha-50131c7`/`sha-cde92bb` not being applied is not visible from outside. It needs `journalctl -u hexta-deploy` and the deploy state files on the server.
  - A new release with the api.yaml fix is required before media can work in production.
