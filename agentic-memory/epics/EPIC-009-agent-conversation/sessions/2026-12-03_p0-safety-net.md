---
epic: EPIC-009
session: 2026-12-03_p0-safety-net
status: in-review
completed: false
date: 2026-12-03
---

# P0 safety net: characterization tests and reply baseline

## Scope

Plan phase P0 steps 3–5 of the [migration plan](../../../plans/2026-12-03_agent-based-conversation-migration_plan.md):
characterization tests pinning current reply/turn behavior, a baseline-metrics report, and this epic. Step 1 (owner
answers Q1–Q7) and step 2 (`AGENTS.md` authorization wording) are out of scope and still OPEN. No application behavior
changes.

## Starting evidence

Branch `claude/p0-agent-safety-net-5eaf6d` from `main` at `0d698f5` (design and plan merged in PR #134). P1
(`feat/p1-fold-connector-health`) and P2 run in parallel sessions and do not touch these files.

## Outcome and decisions

New tests in `services/api/internal/core/service/characterization_agent_migration_test.go` (prefix
`TestCharacterization`):

| Test | Pins |
| --- | --- |
| `NewTurnHandlingByReplyMode` (pure) | `newTurnHandling`: off/default → WAITING_STAFF with `needs_human` and no reason; suggest/auto_send → BOT_ACTIVE; generation 1 |
| `NewTurnByReplyModeOnBothIngressPaths` | simulator `Inbound` and channel `IngressService.Consume` start turns identically per mode (routing job only with the bot on); a second message keeps the state, bumps context revision, supersedes the queued job; ingress never calls the AI |
| `AutoSendGateMatrix` (pure) | `aiCandidate` + `autoSendEligible`: script answers and static clarifying questions auto-send; `requires_review`/`generated` clarifications and every AI-written answer (whatever the AI labels say) never do; unknown script, unknown route, empty text, basis mismatch → handoff; the AI handoff vocabulary is exactly four reasons |
| `RouterHandoffReasonMatrix` | bot handoffs not pinned before: `unsupported_media` (no AI call), `ai_timeout` (run cancelled by job ID), `ai_unreachable`, `ai_basis_mismatch`; each → WAITING_STAFF with reason, generation +1, one audit, nothing sent |
| `ControlGenerationFencesInFlightAIRun` | while an AI run is in flight, claim / assign / staff handoff / claim+return-to-bot fence the job by generation: superseded without reading the run, turn untouched, nothing sent; a new customer message supersedes it and only the new job is routed (and auto-sent) |
| `TurnCommandConflictMatrix` | return-to-bot on BOT_ACTIVE → 409; claim stales a pending proposal and clears `review_pending`; stale `expected_version` → 409 for claim/assign/return-to-bot/handoff; claim of a held turn by another sale or the owner → 409, re-claim by the holder bumps the generation; owner may return a waiting turn to the bot; every command on a closed turn → 409 |
| `StaffRequestedProposalSurvivesNewCustomerMessage` | a person-requested proposal on a staffed turn is NOT superseded by a new customer message and stays sendable (fenced by generation only). Current behavior; P6 should decide it explicitly |
| `ExpiryDueMatrix` (pure) | `ExpiryDue` by lifecycle, `needs_human`, `review_pending`, exact 24 h boundary |
| `ExpiryByHandlingState` | idle bot turns expire, including one with an undecided routing job (the job is then superseded without AI call or send); turns handed to staff by the router never expire |
| `ReplyBaselineReport` | the `reply-baseline` query's counts, handoff rate, by-reason split, latency sample selection and tenant filter |

Already pinned by existing tests (not duplicated):

- mode off default, no routing, regenerate refused — `TestBotOffIsTheDefaultAndNeverRoutes`; return-to-bot refused
  while off — `TestReturnToBotIsRefusedWhileBotIsOff`; switching off drops queued jobs and hands off with `bot_off` —
  `TestSwitchingBotOffDropsQueuedJobsAndHandsOffTheNextMessage`, `TestBotOffHandsOffChannelMessageOnBotTurn`.
- handoff reasons `ai_failed`, `ai_unavailable` (`TestRouterBranchSelectionWithFakeAI`), `ai_run_conflict`
  (`TestRouterHandsOffWhenRunIDHoldsDifferentInput`), `script_inactive`
  (`TestAutoSendSkipsScriptDeactivatedOrArchivedAfterRouting`), AI vocabulary (`TestRouterUsesOnlyKnownAIHandoffReasons`),
  bot_off requeue race (`TestRouterRequeuesJobWhenBotTurnsBackOnDuringRouting`).
- auto_send end to end: `TestAutoSendNeverSendsAIWrittenAnswers`, `TestAutoSendHoldsModelWrittenClarifications`,
  `TestAutoSendSendsOnlyWhileEligible` (takeover before routing, person-requested never auto-sent),
  `TestAutoSendChannelIntentIsCancelledByTakeoverUntilDispatched`, owner-opted AI answers `TestAutoAnswer*`.
- suggest never sends; newer message supersedes a pending proposal — `TestRouterScriptHitInSuggestModeNeverSendsWithoutSale`;
  stale generation send refused, send self-claims — `TestProposalSendAuthorityAndStaleGeneration`; discard —
  `TestProposalDiscardSendsNothing`.
- claim/assign/return races: `TestMessagingConcurrentClaims`, `TestMessagingDeskConcurrentReturnAndReassignment`,
  `TestMessagingDeskHandoffLifecycle`, `TestMessagingClaimReplyAuthorityAndStaleContext`, `TestMessagingDeskAuthorizationAndBounds`.
- 24 h expiry incl. `review_pending`: `TestPendingProposalWaitsForStaffAndBlocksExpiry`, `TestTurnExpiry*`;
  manual close fences bot work: `TestSessionManualCloseFencesBotWorkAndClearsNeedsHuman`.

Baseline metrics: `services/api/cmd/reply-baseline` (README there) with the read-only query in
`repository/reply_baseline_repository.go` and the report type in `core/types/reply_baseline.go`. Output is JSON
`hexta.reply_baseline.v1`: inbound-to-decision and inbound-to-reply latency (p50/p90/avg/max), router handoff rate,
handoffs by `needs_human_reason` (bot vs staff, from `messaging.handoff` audits), auto-sent by route, proposal
outcomes, open turns by reason. Limitation: the schema has no proposal decision timestamp, so decision latency uses
only rows whose decision time is exact (documented). It was NOT run against production.

## Verification and evidence

Local, disposable `pgvector/pgvector:0.8.1-pg17-bookworm` container with `API_TEST_DATABASE_URL`; every DB test
creates and drops its own Atlas-migrated database.

- `go test -race -count=1 -run Characterization ./services/api/internal/core/service/` — PASS (11 tests).
- Mutation spot checks (reverted): disabling the `requires_review` gate, the router's generation fence, or the
  `needs_human` expiry guard each fails the matching characterization test.
- `reply-baseline` run end to end against a freshly migrated disposable DB — valid JSON, exit 0; invalid `-tenant`
  rejected.
- `sh scripts/check-gofmt.sh`, `go vet ./services/api/... ./packages/shared/...`, `go test -race -count=1 ./services/api/... ./packages/shared/...` — PASS locally (DB tests executed).

## Remaining work and handoff

- P0 exit still needs the owner's answers to Q1–Q7 and the `AGENTS.md` wording decision.
- A pre-migration production baseline report is NOT_RUN: running `reply-baseline` against production and where to
  store the output are owner decisions.
- Merge into `main` to be confirmed by the next EPIC-009 session; set this session to done only then.
