# Publishing release acceptance

Run this on the real deployment with a real Facebook test Page before telling anyone publishing works. The local mock
(`./scripts/local.sh --media`) answers like the documentation says Facebook does; it cannot show what Facebook really
does.

## Before

**Every merge into `main` dispatches a release to production** (`docker-ci-cd.yml`), and the stack's migrations
change live tables (phase 3 moves messaging credentials). Do steps 1 and 2 before merging, not after.

1. Apply the API, connector and media migrations of the whole stack to a copy of production data.
2. Create the topics `hexta.publishing.intent.v1` and `hexta.publishing.result.v1`, **before** any new consumer
   starts (a consumer that starts without its topic receives nothing until restarted).
3. Merge stack #205 from the bottom. `META_PUBLISHING_ENABLED` stays off, so nothing is published yet.
4. Deploy media, then AI, then the connector, then the API and web.
5. Add the processes: `publishing-worker` (API image, `./publishing-worker`) and a connector with
   `CONNECTOR_ROLE=publisher`. Both need `MEDIA_GRPC_ADDR` and `MEDIA_INTERNAL_TOKEN`. The connector must reach
   `graph.facebook.com`, `graph-video.facebook.com` and `rupload.facebook.com`.
6. Media must be on storage Facebook can fetch from (R2), with the web origin allowed by its CORS rule.
7. Give the Meta app `pages_manage_posts` and `pages_read_engagement`, check `META_GRAPH_VERSION` (default `v21.0`;
   video calls were written from the v27.0 docs), then set `META_PUBLISHING_ENABLED=true` on the API and worker.

Rollback: set `META_PUBLISHING_ENABLED=false` (nothing more is sent; scheduled posts wait, and fail as missed after six
hours). Messaging does not depend on publishing.

## On a real test Page

Record the date, the Graph version and the result of each. All are **NOT_RUN** as of 2026-12-08.

| # | Check | Expected | Result |
| --- | --- | --- | --- |
| 1 | Settings › Channels › Grant posting access | Page shows posting access | |
| 2 | Text post, publish now | Published; link opens the post | |
| 3 | Link post | Preview card on the Page | |
| 4 | One photo | Published with the text | |
| 5 | Album of 3 photos | One post, order kept | |
| 6 | Video (MP4) | Processing, then Published | |
| 7 | Reel (9:16, 10 s) | Processing, then Published as a Reel | |
| 8 | Reel upload from the R2 link | Facebook fetches it (it refuses hosts whose robots.txt blocks `facebookexternalhit`) | |
| 9 | Scheduled post 10 minutes ahead | Goes out on time, once | |
| 10 | Remove posting permission in Facebook, then publish | Failed with "no posting access"; Messenger still works | |
| 11 | Restart the connector while a video is processing | Finishes; the Page shows one video | |
| 12 | Stop the connector, publish, start it again | Goes out once | |
| 13 | Editor submits, approver approves | Published only after approval | |
| 14 | Another workspace cannot see these posts | Nothing visible | |

## Local run on the mock platform (2026-12-08)

All services built from their images and started with `./scripts/local.sh --media`, driven in a headless browser.
This proves Hexta's side only; the mock is not Facebook.

| Check | Result |
| --- | --- |
| 1 connect a Page through the mock consent, posting access on | PASS |
| 2–7 text, link, photo, album, video, Reel | PASS |
| 10 permission refused | PASS: Failed with the posting-access reason |
| 11 connector restarted while a video was processing | PASS: published, one publish call |
| 12 connector stopped, post made, connector started | PASS: published, one publish call |

Messaging end-to-end tests (`test/e2e`) on the same stack: inbound media and avatars on both platforms, bot script
auto-reply and handoff PASS. Five tests FAIL with 404 because they still call turn claim and proposal routes that were
removed from `main` before this work (`b4f0302`); they need updating.

## Known gaps to decide on

- A publish failure for an expired login or a missing permission does not change the channel's status in Settings.
- A Page deselected in a later Facebook consent keeps its old permission record until publishing fails.
- The composer does not warn beforehand that a Page lacks posting access.
- AI suggestions have no per-workspace rate or cost limit.
- Times are in the browser's time zone; there is no workspace time zone.
