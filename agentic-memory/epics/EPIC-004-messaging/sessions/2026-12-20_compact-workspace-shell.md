---
epic: EPIC-004
session: 2026-12-20_compact-workspace-shell
status: done
completed: true
date: 2026-12-20
---

# Compact workspace shell and inbox layout

## Scope

Web-only layout change requested by the owner on 2026-12-20: a denser workspace, modelled on the desk tool the owner uses at work. Parent epic EPIC-004 (owner of the desk). It also touches the workspace shell and settings frame, which every module shares, and deletes the consultant screens recorded under [EPIC-002](../../EPIC-002-ai-runtime/sessions/2026-11-03_shopping-consultant.md). No API, schema, contract or deployment change.

## Starting evidence

- Branch `feat/inbox-compact-layout`, one local commit `12d5cb5e` on `main` at `a818cfda`, previewed locally by the owner and committed at the owner's request; no pull request.
- `main` then removed publishing (PR #223), so the commit no longer applied: it still read `usePublishingAccess` and the `publishing` / `approver` navigation flags.
- EPIC-013's [migration plan](../../../plans/2026-12-20_thread-agent-session-migration_plan.md) asks for this branch to be merged or dropped before its phase R3, which reworks the same screens.

## Outcome and decisions

IMPLEMENTED on the branch, unmerged. Rebased onto `origin/main` at `8436f62b` as `3f455c9b`; conflicts in `components/layout/nav-config.ts` and `components/layout/sidebar-nav.tsx` were resolved by keeping the new `hidden` group flag and the collapsible rail while dropping every publishing field and hook. `apps/web/AGENTS.md` and the two i18n message files merged without conflict.

User-visible changes, all in `apps/web`:

- The workspace header bar is gone. Language, theme, "My workspaces" and sign out moved to an account menu at the foot of the sidebar (`components/layout/sidebar-account.tsx`).
- The sidebar collapses to an icon rail whose groups open their links in a flyout; the choice is remembered in the browser (`use-sidebar-collapsed.ts`, `nav-rail-group.tsx`). The workspace switcher has a rail form.
- The inbox fills the viewport with no page padding. Its list has a one-line header: filter as a dropdown, live dot, waiting-staff bell with count, sort and refresh (`inbox-list-header.tsx`, `inbox-filter-menu.tsx`). List, thread and customer columns share borders instead of being separate cards.
- Settings pages lose the horizontal tab bar; the sidebar is the only navigation between them. `SettingsTabs` keeps a screen-reader heading only.
- The Operations group (work items, workflows) is hidden from the sidebar behind a `hidden` flag in `nav-config.ts`; its routes still resolve.
- The storefront and checkout consultant pages are deleted with their components, hooks, services, tests and the `consultant`, `storefront` and `checkout` message groups.

Owner decisions carried by the commit (2026-12-20): no settings tab bar; Operations hidden until the order features behind work items are ready.

Facts left for the owner, not changed here:

- The thesis lists a staff consultant as a functional requirement (`hexta-thesis/chapters/03-system-design.tex` line 75, `chapters/03-pillar3-ai.tex` line 126). The PRD does too: FR-2.8 (Must) and screen S-08 in `docs/specs/prd/mvp-2-catalog-orders.md`. After this change no web screen offers it. The backend consultant API (`POST /api/v1/ai/converse`) is untouched.
- `registerWorkspace.aiTitle` / `aiBody` on the workspace registration page still advertise an "AI shopping consultant".

## Verification and evidence

Run on the rebased commit, 2026-12-20:

- `pnpm install --frozen-lockfile`: PASS.
- `pnpm --filter web lint`: PASS (exit 0, no findings).
- `pnpm --filter web build`: PASS (exit 0) after deleting the stale, git-ignored `apps/web/.next/dev/types`; the first run failed type checking only on that generated file, which still imported the removed publishing pages. The route list has no `storefront`, `checkout` or `publishing` route.
- Leftover search in `apps/web` for `publishing`, `usePublishingAccess`, `storefront`, `consultant`, `checkout`, `settingsTabs`: only unrelated uses remain (script and workflow "publishing" wording, the `SettingsTabs` component, the registration copy above).

Browser acceptance (separate from lint/build), `next dev` behind a same-origin proxy to the local test stack, desktop viewport 1024×768, owner account of a seeded workspace, Vietnamese locale:

- Inbox: empty state, and a workspace with 200 conversations; list, filter dropdown, waiting bell, opening a thread, customer panel. Light and dark.
- Sidebar expanded and collapsed, rail flyout, workspace switcher on the rail, collapsed state kept across navigation. Light and dark.
- Settings › Channels: no tab bar, sidebar item active. Light and dark.
- Account menu: language, theme, workspaces, sign out; sign out returns to the login page.
- `/storefront` returns 404; `/work` (hidden group) still renders.

NOT_RUN:

- Mobile and tablet layouts. One look at 375 px showed the sidebar stacked above the page, as on `main`; nothing was operated there.
- Member (non-owner) account, English locale, keyboard-only operation and screen readers.
- Sending, claiming, assigning or closing from the desk; realtime updates; the other settings pages; overview, statistics, sales and scripts pages beyond loading the shell around them.
- The production image and the test cluster. The local stack's API predates the publishing removal.
- In `next dev` the framework's own indicator covers the account button on the collapsed rail; this was not rechecked in a production build.

## Remaining work and handoff

[PR #226](https://github.com/TruongHoang2004/Hexta/pull/226) against `main` is open and unmerged; merging releases to the test cluster. Owner to decide the consultant mismatch above. EPIC-013 phase R3 should start from this layout once merged. Follow-up not done here: the theme toggle in `packages/ui` has an English-only accessible name.

## Follow-up — merged (2026-12-20)

The statements above that call the branch unmerged and the pull request open describe the state before this follow-up.

- [PR #226](https://github.com/TruongHoang2004/Hexta/pull/226) was merged into `main` as `2a7d5e53` on the owner's go-ahead, after every pull request check passed on head `3713a401` (frontend lint and build, the seven Docker image builds; the release dispatch job is skipped on pull requests). Merge verified on `origin/main`.
- The `main` push started Docker CI/CD for `2a7d5e53`. NOT verified in this session: that run's result, the `Hexta-infra` tag bump, the Argo CD rollout and the page on the test cluster.
- The NOT_RUN list above still stands (mobile and tablet layouts, member account, English locale, keyboard and screen readers, desk actions). The consultant mismatch with the thesis and the PRD is still the owner's to decide.
