---
epic: EPIC-013
session: 2026-12-20_r2-team-members
status: done
completed: true
date: 2026-12-20
---

# R2: teams of members

## Scope

Phase R2 of the [migration plan](../../../plans/2026-12-20_thread-agent-session-migration_plan.md) (section 4, "R2 —
Teams of members"), decision D7 of the [design](../../../designs/2026-12-20_thread-agent-session_design.md): a team
holds tenant members, a person may be in several teams. Nothing from later phases: `team_agents`, human agent rows,
inboxes and routing are untouched and still read. No user-visible change. Parent epic: [EPIC-013](../README.md).

## Starting evidence

- Branch `feat/epic-013-r2-team-members` in worktree `Hexta-epic013-r2`, cut from `origin/main` `72c6932d` (merge of
  PR #230, R1). R1 merged first, so this branch carries no Atlas checksum conflict with it. Delivered as
  [PR #231](https://github.com/TruongHoang2004/Hexta/pull/231) (merged; see the follow-up below).
- No R2 worktree, branch or PR existed when this session started. PR #229 (another session: "R0 merged" docs) is open
  and edits the epic README, plan and CHANGELOG too; whichever merges second resolves the text conflict.
- Plan checked against the code: `agentSync.memberJoined`, team create and update (`ReplySettingsService.CreateTeam`,
  `UpdateTeam`, `validTeam`, `MessagingRepository.InsertTeam`, `SaveTeam`), the readers (`MessagingRepository.Team`,
  `AgentRepository.Teams`), the team DTOs and the web files exist. One gap: the API has no tenant member removal path
  (members are only added; `agent_foundation_db_test.go` simulates a removal with SQL), so "removing a tenant member
  deletes that member's `team_members` rows" has no caller. Not a design change; recorded as a plan amendment.

## Outcome and decisions

### Schema (Atlas)

`team_members (tenant_id varchar(36), team_id uuid, member_id varchar(255), created_at timestamptz)`, primary key
`(tenant_id, team_id, member_id)`, foreign key `(tenant_id, team_id)` → `teams` with `ON DELETE CASCADE` (like
`team_agents`), index `idx_team_members_member (tenant_id, member_id)`. `member_id` is `tenant_members.user_id`, which
belongs to the core context: no foreign key (the bounded-context test forbids one). Same text in `api.sql` and
`conversation.sql`; `bot.sql` unchanged.

History: `migrations/api/20261220120051_team_members` (generated), `20261220120100_team_members_backfill` (created
with `atlas migrate new`, data only); `migrations/conversation/20261220120053_team_members` (generated; that database
is applied nowhere). Diffs generated with the host Atlas CLI against Atlas's disposable `docker://postgres` dev
database, as in R1.

Backfill on existing data: every `team_agents` row whose agent has a `member_id` becomes a `team_members` row with the
same team and time (bot agents are skipped; a disabled human agent's rows are copied, so the two tables are equal
right after the migration). Plain `INSERT … SELECT` on small tables. The previous image keeps working during the
rollout and after a rollback: it never reads `team_members`; teams it changes meanwhile leave `team_members` stale
until the next team save (the agent foundation check would report it), and a member it adds is missing from the
default team's `team_members` until rejoining. Nothing reads `team_members` for behavior until R3 and R5.

### Code

- `types.Team.MemberIDs`, `types.TeamInput.MemberIDs`, `types.TeamMemberRef`; `agentmodel.TeamMember`; the team
  mapper takes both lists. `MessagingRepository.Team` and `AgentRepository.Teams` read `team_members`.
- `validTeam` accepts `member_ids` (user IDs) or the older `agent_ids`; when both are given they must name the same
  people. Every member must be a current tenant member with an active human agent (new
  `ActiveTeamMembers`, which replaces `ActivePersonAgents` and now also requires the membership row). It fills both
  lists; `replaceTeamMembers` (was `replaceTeamAgents`) writes both tables. Audit records both lists.
- `agentSync.memberJoined` also inserts the default team's `team_members` row. New `agentSync.memberLeft` removes the
  member from every team in both tables; no caller yet (see above).
- DTO: `Team.member_ids`; `TeamRequest.member_ids` (`required_without=AgentIDs`, entries 1–255 characters) and
  `agent_ids` (`required_without=MemberIDs`, UUIDs). Swagger regenerated; only `name` stays required in the schema.
- `testutil.TeamMembersCheckSQL` is the R2 exit checker (pairs only one of the two tables holds); the agent
  foundation check runs it and also requires every member in the default team's `team_members`, so every test that
  calls `RequireAgentFoundation` now checks the dual write. `bounded_context_boundary_test.go` lists `team_members` in
  the conversation context.
- Web: `Team.member_ids`, `TeamInput.member_ids`, `Responder.member_id` (people); the team form toggles members by
  user ID and the team list names them by user ID. Same screens and texts.

### Tests

- New `repository/team_members_db_test.go`: `TestTeamMembersBackfill` (pre-R2 rows via `DatabaseBefore`: two teams,
  an active and a disabled member, another tenant; pairs, kept time, checker clean) and
  `TestTeamMembersFollowJoinAndLeave` (join writes the default team row, `memberLeft` empties both tables for that
  member in every team, rejoin restores the default team only).
- New `core/service/team_members_test.go` `TestTeamsNameMembersByUserID`: create by `member_ids`, by `agent_ids`, by
  both; refusals (no members, unknown member, agent without membership, other tenant's member, lists that disagree or
  differ in size, malformed ids); update replaces both tables; the team list reads `member_ids`.
- New `present/http/dto/agent_test.go` `TestTeamRequestValidation`; `agent_controller_test.go` checks the default
  team's `member_ids`; web `bot-inbox-forms.test.mjs` checks that people carry their member id.

## Verification and evidence

Run on the branch's working tree. DB-backed tests used a disposable Compose fixture (project `hexta-r1-fixture`,
recreated for this session: PostgreSQL 17 with pgvector, Kafka 7.6.1, Redis 7.4 on ports 55469, 59212, 56499), with
`media_fixture` and `connector_fixture` migrated and the role `hexta_api_app` created first, as in the R0 record.

| Check | Command | Result |
| --- | --- | --- |
| Format | `sh scripts/check-gofmt.sh` | PASS |
| Vet | `go vet` on the seven workspace patterns | PASS |
| Race tests | `go test -race -p 1 -count=1` on the seven patterns with the test database, app role, Kafka and Redis variables set | PASS: 65 packages ok, 0 failed, 370 s |
| Kafka SASL/TLS and Redis AUTH/TLS live tests | `TestSecurityPublishAndReadLive`, `TestRedisSettingsAuthenticateLive` | NOT_RUN: skipped, no secured broker or Redis |
| Atlas history | `make migrate-validate` | PASS (all six histories) |
| Desired schema = history | `atlas migrate diff ci_schema_check --env api` / `conversation` / `bot` | PASS: in sync |
| Upgrade with data | `TestTeamMembersBackfill` (seeds before `20261220120051`, applies the rest) | PASS |
| Swagger | `make swagger` | regenerated; diff limited to `member_ids` on `Team` and `TeamRequest` and `agent_ids` no longer required |
| Web lint and build | `pnpm --filter web lint`, `pnpm --filter web build` | PASS |
| Web form tests | `node --test apps/web/modules/conversations/services/bot-inbox-forms.test.mjs` | PASS: 4 tests |
| End-to-end suite | temporary stack `COMPOSE_PROJECT_NAME=hexta-r2-e2e ./scripts/local.sh --media up --build -d --wait` from this working tree (migrations up to `20261220120100`), then `cd test && HEXTA_E2E=1 HEXTA_API_URL=http://localhost:8080 HEXTA_WEB_URL=http://localhost:3000 HEXTA_MOCK_URL=http://localhost:58090 go test -count=1 -v ./e2e/...` | PASS: 5 tests passed, 0 failed, 1 skipped (opt-in evidence seed), 34 s |
| R2 and R1 checkers on the E2E data | `TeamMembersCheckSQL` and `ThreadSeqCheckSQL` with `psql` on the stack's `hexta_demo` | 0 findings each; 5 members, 5 `team_members` rows, 5 `team_agents` rows |
| Browser check of Settings › Bots & inboxes › Teams | none | NOT_RUN: no manual UI pass; the form logic is covered by lint, build and the form test only |

The E2E stack was removed with its volumes and images and the generated `infrastructure/.env.local*` deleted; the
fixture was removed after the runs. `hexta-test` was not touched.

## Remaining work and handoff

- Merge is the owner's; merging releases to the test cluster.
- When member removal is added, it must call `agentSync.memberLeft` in the same transaction.
- R3 creates team agents and reads teams; R5 authorizes claims by `team_members` (E8). R7 drops `team_agents` and
  `agent_ids`.

## Follow-up: merged and released (2026-12-20)

- The owner asked to merge once CI was green. PR #231 was merged into `main` as `322c1736` (merge commit) at head
  `6a137d18` with every check green; `Backend CI` and `Docker CI/CD` on `main` passed and the release moved
  `Hexta-infra` to `sha-322c173`.
- Read-only `kubectl` (context `hexta-k3s`): all eleven deployments of namespace `hexta` run `sha-322c173` and are
  ready; 13 pods Running; the first 10 minutes of logs of `messaging-command`, `ingress`, `api` and `bot-worker` hold no
  error line. NOT_RUN: the R2 checker on the cluster database (needs the data host).
