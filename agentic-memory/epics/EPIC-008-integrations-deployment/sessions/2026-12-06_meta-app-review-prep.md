---
epic: EPIC-008
session: 2026-12-06_meta-app-review-prep
status: in-review
completed: false
date: 2026-12-06
---

# Meta App Review preparation (repository side)

## Scope

Owner decision 2026-12-06: take the Facebook app to Live through App Review. This session covers the repository and
deployment checks; Business Verification, app settings, recordings and submission are owner actions.

## Starting evidence

Branch `claude/meta-app-review` from `origin/main` at 52fac9b (worktree `../Hexta-meta-review`). Meta requirements
read from developers.facebook.com on 2026-12-06 (permissions reference, Messenger app review, submission walkthrough,
App Review introduction, app modes); the data deletion page returned 404.

## Outcome and decisions

- `/privacy` (landing and web, identical): final bilingual policy (Vietnamese, English section) replacing the draft:
  Facebook Page and Messenger data, purposes, service providers (Anthropic, TypeSafe, Cloudflare R2, Meta, Telegram),
  retention (attachments 180 days, Page token deleted on disconnect, deletion within 30 days), security, contact.
- New `/data-deletion` (landing and web): bilingual instructions for businesses and for people who messaged a Page;
  acknowledgement within 3 business days, deletion within 30 days. Legal nav, landing sitemap and footer link added.
  The 3-day and 30-day commitments and the no-training statement are owner commitments to confirm.
- `docs/meta-app-review.md`: app settings, per-permission use-case texts, reviewer steps, recording scripts, checklist.
- Production reviewer account `meta-reviewer@hexta.org` with approved workspace "Meta Review Shop" (tenant request
  afca0366-4782-46ea-9698-a2343af55923); password kept outside the repository.

## Verification and evidence

- `next build` PASS for apps/landing and apps/web; landing pages served and checked for both language sections.
- `tsc --noEmit`: landing PASS; web reports the pre-existing generated `LayoutProps` type only (build passes).
- Webhook on k3s (https://app.hexta.org/webhooks/facebook): verify 200 with challenge echo (0.45 s), wrong token 403,
  unsigned POST 403, signed POST 200 (0.43 s).
- Real Meta OAuth, Page subscription and Messenger send: NOT_RUN (owner's role user in Development mode).

## Remaining work and handoff

Owner: Business Verification, app settings and icon, finalize Terms, one successful call per permission, three
recordings, submit; Live only after approval. Commit/PR not created yet.
