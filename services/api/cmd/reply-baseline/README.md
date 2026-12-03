# reply-baseline

Read-only operator command that prints the bot reply-flow baseline as JSON (`kind: hexta.reply_baseline.v1`). It is
the comparison point for the agent-based conversation migration ([EPIC-009](../../../../agentic-memory/epics/EPIC-009-agent-conversation/README.md),
plan phase P0 step 4); no tracing service is involved.

## What it reports

For router jobs (`messaging_reply_proposals`) created in the window `[to - since, to)`:

| Field | Meaning |
| --- | --- |
| `proposals` | jobs in the window: customer-triggered vs person-requested (regenerate) |
| `outcomes`, `outcomes_by_route` | jobs by current status (`routing`, `pending`, `sent`, `auto_sent`, `discarded`, `superseded`, `handed_off`, `no_candidate`), and by route |
| `auto_sent` | automatic bot sends by route (`script`, `clarify`, `answer`) |
| `staff_sent` | staff-sent proposals split by whether staff edited the text |
| `inbound_to_decision_ms` | customer message (source time) to router decision; only jobs whose decision time is exact: `auto_sent`, `pending`, `handed_off`, `no_candidate` |
| `inbound_to_reply_ms` | customer message to the reply sent from a proposal, `auto_sent` (bot) vs `staff_sent` |
| `decided_customer_jobs`, `router_handoffs`, `handoff_rate` | router handoffs among decided customer-triggered jobs |
| `handoffs_by_reason` | audited `messaging.handoff` in the window by `needs_human_reason`, bot vs staff |
| `open_turns_by_needs_human_reason` | snapshot at run time of open turns waiting for a person (`none` = raised without a reason, e.g. bot off) |

Latencies are `count`, `p50`, `p90`, `avg`, `max` in milliseconds. A channel message's time is the provider's source
time, so webhook delay is included. Sent/discarded/superseded jobs are excluded from decision latency because the
schema has no decision timestamp and their `updated_at` is a later staff or supersede step.

The output contains only counts and durations: no message text, customer or staff identifiers.

## Running

Use the trusted operator environment that already holds `API_DATABASE_URL`. All queries run in one read-only
`REPEATABLE READ` transaction, so the numbers come from one snapshot.

```sh
API_DATABASE_URL=... go run ./services/api/cmd/reply-baseline -since 168h
API_DATABASE_URL=... go run ./services/api/cmd/reply-baseline -tenant <workspace-id> -to 2026-12-03T00:00:00Z -since 720h -out baseline.json
```

Flags: `-tenant` (default every tenant), `-since` (window length, default `168h`), `-to` (RFC 3339 end, default now),
`-out` (file instead of stdout, mode 0600).

Running it against production, and where to keep production reports, is an owner decision; reports may reveal
per-tenant volumes, so do not commit tenant-specific production output without that decision. Tests cover the query
on isolated Atlas databases (`TestCharacterizationReplyBaselineReport`).

See also [turn-assignment-check](../turn-assignment-check/README.md), the read-only consistency check of the P3
turn assignment dual write.
