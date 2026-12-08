# Publishing in Hexta on a platform plugin framework

Date: 2026-12-08. Status: TARGET, approved by the owner on 2026-12-08; no runtime changes yet.

## Decisions

- DECIDED (owner): merge PostPilot's publishing into Hexta. This supersedes the part of the
  [2026-10-27 SaaS platform proposal](2026-10-27_saas-app-platform_design.md) that keeps PostPilot a separate product
  owning channel bindings and publishing.
- DECIDED (owner): full PostPilot parity; separate processes where useful; start with empty data; build Facebook only.
  Instagram, TikTok and Zalo OA must fit the plugin framework later.
- PostPilot is a behavior reference only. Its auth, database driver, queue and storage are not ported.
- Found in phase 0: `main` also has a `testplatform` connector plugin (2026-12-06, off by default). Phase 2 ports it to
  the framework together with Facebook and Telegram, and phase 3 includes its connections in the backfill.
- Phase 2 refinement: dropping the database CHECKs on `platform` moves to phase 3, so phase 2 has no migration.
  `Discoverer` and `Inspector` are added with their first implementations (phase 4).
- Phase 3 refinement: messaging keeps reading its own connection credentials. Grants are written alongside, in the
  same transaction and reconciled at connector startup, and are read first by publishing. This avoids moving live
  Messenger and Telegram sends; it replaces "messaging reads through grant" and its rollback columns.
- Channel ids are derived from tenant, platform and account, so both services agree without exchanging them.
- Phase 4 refinement: posting access is `channels.granted_scopes` compared with the API's channel type registry (no
  separate `channel_publishing` table, and the screen does not read the connector's descriptors; Facebook declares
  publishing there in phase 8 with its publisher). Permissions are read only for Pages being authorized: a Page left
  out of a later Facebook consent keeps its old record until publishing rechecks it.
- Phase 5: the resolver is `types.ResolvePublishingAccess`. Only the tenant owner and admins manage groups; the group
  `manager` role grants no channel configuration. A group role ends when the person leaves the tenant.
- Phase 6: `approved_revision` is set only by an approver's or manager's own action, so the dispatcher must recheck
  approval for posts an editor scheduled directly. Scheduling does not require posting access yet; dispatch checks it.
- Phase 7: the intent is keyed on `channel_id` and carries text and link only; media references are added later as new
  fields. A result may be retryable only when its status is `failed`.
- Phase 8: the connector publisher records `committing` before the public call, so a lost worker means `unknown`, never
  a second call. Retryable only for `rate_limit` and `transport` failures known to have created nothing. A post still
  processing one hour after commit is `unknown`. `processing` and the final result are separate events and may arrive
  out of order: the consumer ignores `processing` after a final status. Permissions are not rechecked against stored
  scopes; the provider's answer decides.
- Phase 9: a due post is sent only when its content is approved or whoever scheduled it may still publish directly;
  otherwise it returns to approval. Retries (1, 5, 15 minutes) apply only to retryable failures. An attempt without a
  result two hours past its send deadline is `unknown`. A person publishes again or resolves `unknown`. An
  `auth_expired` publish result does not yet mark the channel's connection expired (the result carries no connection
  version to fence it), and `permission_missing` does not clear the recorded permissions.
- Phase 10: the Publishing sidebar group shows only to people with a channel, so it is hidden while publishing is off.
  Times are shown and entered in the browser's time zone (there is no workspace time zone). Posts list latest scheduled
  first. Single-post approve and reject are on the post card; the bulk approvals screen stays phase 13. The composer
  does not warn beforehand that a channel lacks posting access; such a post fails with that reason.
- Phase 11: a post has up to 10 images (a photo or an album), never together with a link. Media pins them when the
  post is saved; the worker releases them hourly once no unfinished post uses them. Only the uploader (or an edit of the
  post already holding it) can attach an image. The connector resolves image URLs at publish time and stores none.
- Phase 12: a post takes one video (100 MB) instead of images, optionally as a Reel (3–90 s when the duration is
  readable). A video is one `file_url` call and then polled; a Reel is uploaded unpublished, published once, then polled.
  Publish steps may take 5 minutes (lease 6). Built from Meta's v27.0 docs, which do not document `file_url` in the
  video guide (only in the reference) nor a `status` field on the Video node (only in the Reels guide): both need a real
  Page. `META_GRAPH_VERSION` still defaults to v21.0.
- Phase 13: Approvals is shown to people who may approve on some channel. A selection keeps the version that was seen,
  so a post edited meanwhile drops out; bulk decisions stay all-or-nothing and carry one optional note.
- Phase 14: a library item is copied into posts through the normal create (`library_item_id`), so the same roles and
  approval apply and the composer can adjust the copy. "Archive after publish" needs the right to edit the item. Items
  keep their media pinned, archived ones too, until deleted. Items bound to a disconnected channel are hidden until it
  reconnects. The list holds the 200 most recently changed; search narrows it.
- Phase 15: every item goes to every chosen channel (at most 100 items, 500 posts), all or none, after a preview. Items
  without their own time take the plan's slots in the chosen time zone; nearby posts on those channels push a slot on.
  Library items can be added to a bulk request; bulk does not archive them.
- Phase 16: suggestions are a synchronous internal AI call (no durable run, no retry), for people who may write posts.
  The suggestion is shown beside the draft and replaces it only on request. Nothing is saved or published by AI. There
  is no per-tenant rate or cost limit on this call yet.
- Phase 17: the local mock platform serves publishing, so the release scenarios run on the container stack. The live
  Page checks are listed in `docs/testing/publishing-acceptance.md` and are not run: there is no Meta app yet.

## 1. Connection model (three layers)

| Layer | Meaning | Stored |
|---|---|---|
| **Grant** | What the user consented to: secrets, scopes, expiry | `connector.grants`: sealed access + refresh token, scopes, `access_expires_at`, `refresh_expires_at`, status, version |
| **Channel** | One platform account (Page, bot, IG account, TikTok creator, OA) | `channels` (API) + `connector.channels` (points to a grant). Unique per platform+account, stable across reconnect |
| **Capability** | What Hexta may do with it: `messaging`, `publishing` | Independent status: `not_granted`, `active`, `paused`, `expired`, `error`, `unsupported` |

- One grant can reach many channels; a channel can have one capability or both.
- `messaging_connections` stays the source of truth for messaging (threads and inboxes reference it); it only gains `channel_id`. Publishing gets its own `channel_publishing` row and never depends on a messaging connection.
- A publishing failure changes only publishing. Only a dead grant expires both.
- Token refresh runs in the connector, one refresher per grant (row lock + version), so rotating refresh tokens are not used twice.

## 2. Plugin framework (`services/connector/internal/plugin`)

Replace the boolean `Capabilities` struct with a descriptor plus optional interfaces; `NewRegistry` keeps rejecting a plugin that declares what it does not implement.

```go
type Descriptor struct {
    Platform     string
    ChannelKinds []string
    Auth         AuthKind        // OAuthCode, OAuthRefresh, StaticToken
    Webhook      WebhookScope    // PerApp, PerChannel, None
    Messaging    *MessagingSpec  // nil = unsupported; scopes, reply window, media kinds
    Publishing   *PublishingSpec // nil = unsupported; scopes, formats, limits, extra option fields
}
```

| Interface | Methods | Notes |
|---|---|---|
| `Authorizer` | `AuthURL`, `Exchange` | OAuth platforms |
| `TokenVerifier` | `Verify(token)` | bot tokens (today's `GetMe`) |
| `Discoverer` | `Discover(grant)` → accounts | one grant, many channels |
| `Refresher` | `Refresh(grant)` | expiring tokens |
| `Inspector` | `Permissions(grant, account)` | drives "Grant posting access" |
| `Subscriber` | `Subscribe`, `Unsubscribe` | webhooks |
| `Webhook`, senders | existing interfaces | unchanged |
| `Publisher` | `Validate`, `Prepare`, `Commit`, `Poll` | see below |

`Publisher` contract, which makes duplicate safety generic:
- `Prepare`: repeatable, invisible to the public; may answer "not ready, retry later".
- `Commit`: the single call that creates public content; never repeated.
- `Poll`: read-only status after commit.

The descriptor is served at `GET /internal/v1/platforms`; the API and web render connect buttons, composer limits and option fields from it. Per-channel post options are `jsonb`, validated by the plugin.

Remove hard-coded platform branches: `transport/http.go` (~139, ~203), `service/channel.go` (~146), `bootstrap/run.go` (sender map), and the DB CHECKs on `platform` in `connector.connections` and `channel_oauth_states`.

A shared contract test (`plugintest.Run`) is mandatory for every plugin, plus a **fake publish-only plugin with refresh tokens** to prove non-Facebook shapes work.

### How future platforms fit (check official docs when built)
| Platform | Auth | Capabilities | Publish shape |
|---|---|---|---|
| Facebook (now) | OAuth, Page token | both | commit; albums prepare; video polls |
| Telegram (messaging today) | static bot token | messaging; channel posting later | commit |
| Instagram | OAuth (Instagram or Facebook login) | both | create container (prepare) → `media_publish` (commit) |
| TikTok | OAuth | publishing | init (commit) → poll. Unaudited apps post privately only |
| Zalo OA | OAuth, refreshable | both | **unverified**: official docs not found |

## 3. Processes
| Process | Work |
|---|---|
| `api` | Publishing HTTP endpoints, AI caption proxy |
| `publishing-worker` (new, `services/api/cmd/`) | Scheduler: dispatch due posts; consume results; reap stale attempts; unpin media |
| `ingress` | Relays `domain_events`, including publish intents |
| `connector-publisher` (new, `CONNECTOR_ROLE=publisher`) | Intents → `connector.publish_jobs`; leased pool runs `Prepare/Commit/Poll`; refreshes tokens |
| `connector-worker` | Relays publish results |

## 4. Publishing data and events
- API: channel groups (+ channels, members), batches, posts, post media, attempts, reviews, library items.
- Connector: `publish_jobs`; allow the result topic in `outbound_events` CHECK.
- Media: `pinned` + `SetPinned` (non-avatar objects are deleted after 180 days).
- `hexta.publishing.intent.v1` / `result.v1`, keyed on `channel_id`; content snapshot and media ids, no URLs or tokens.
- States: draft, pending_approval, rejected, scheduled, publishing, processing, published, failed, unknown, cancelled.
- Only the dispatcher moves scheduled → publishing (`SKIP LOCKED`, rechecks capability, media, approval). Results apply only to the current attempt.
- Timeout/5xx at commit = `unknown`, resolved by a person. Auto-retry (1/5/15 min) only definite rejections and pre-commit failures.

## 5. Role defaults (change if wrong)
Owner and tenant `admin` = MANAGER; members take their highest group role; ungrouped channels are owner/admin only. Posts over 6 hours late fail as `missed_schedule`. Approvers may approve their own posts.

## 6. Phases (one PR each)
| # | Work | Verify |
|---|---|---|
| 0 | Design doc + EPIC-010 in `agentic-memory/` (supersedes the separate-app decision of 2026-10-27); connector in CI; start Meta App Review; test video/reel on a real Page | CI green |
| 1 | Tenant box to sidebar bottom | lint, build, browser |
| 2 | **Plugin framework**: descriptor, interfaces, port Facebook and Telegram, remove platform branches, contract tests. No behavior change | existing connector tests, mock platform end to end |
| 3 | **Grants and channels**: new tables, backfill from existing connections, messaging reads through grant; keep old columns for rollback | backfill test; live Messenger and Telegram send/receive |
| 4 | Publishing capability: scopes, "Grant posting access", `META_PUBLISHING_ENABLED`, Channels screen driven by descriptors, paginate Pages | missing/partial/full scopes; Messenger unaffected |
| 5 | Channel groups and roles (`publishing_access.go`, quick-reply layer pattern) | role matrix, cross-tenant |
| 6 | Posts: create, fan-out, edit, cancel, submit, review (port `domain/{post,schedule}.go`) | transitions, concurrency |
| 7 | Event contracts + result relay. Deploy before 9: `relayOutbound` marks unknown topics as sent | catalog, relay tests |
| 8 | Connector publisher: Facebook text and link | crash per stage, duplicates, timeout; fake plugin |
| 9 | `publishing-worker`, publish now, retry, resolve unknown; Dockerfile, compose, Helm | two dispatchers; end to end |
| 10 | Compose and calendar UI (2 PRs), nav group, i18n | browser, timezone edges |
| 11 | Photos, albums, media pinning | pin survives sweep; live R2 |
| 12 | Video and reels with polling | takeover mid-poll; live |
| 13 | Approvals screen | roles; stale version 409 |
| 14 | Content library | edits never change scheduled posts |
| 15 | Bulk scheduling (100 items, 500 posts, atomic) | DST, conflicts |
| 16 | AI captions (`providers/base.py`, `app.py`) | provider down, permission |
| 17 | Release acceptance on a live Page | six formats, revoked permission, restart mid-video |

First usable release: after phase 10 (text and link).

## Risks
- Phase 3 moves live messaging credentials: backfill, keep old columns, drop them in a later PR.
- Meta App Review gates outside users.
- A framework designed against one real publisher may need adjustment when Instagram or TikTok arrive; the fake plugin reduces but does not remove this.
- Re-consent can drop other Pages if deselected; recheck all and warn.
- Local media is unreachable by Facebook; production needs media + R2. Video limit 100 MB.

## Verification (every phase)
`sh scripts/check-gofmt.sh`; `go vet`, `go test -race` for api, shared, connector; `make migrate-diff` + `make migrate-validate`; `make swagger`; `pnpm --filter @hexta/sdk test`, `pnpm --filter web lint build`; AI `uv run pytest`. Follow `rules/api-service/08-verification.md`; record unavailable checks as NOT_RUN.
