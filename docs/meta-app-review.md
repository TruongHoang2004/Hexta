# Meta App Review submission kit

Status: prepared 2026-12-06, not submitted. Owner actions (Business Verification, app settings, recordings,
submission) are listed at the end. Meta's requirements were read from developers.facebook.com on 2026-12-06; recheck
them before submitting.

## App settings

| Field | Value |
| --- | --- |
| Privacy Policy URL | https://hexta.org/privacy |
| User data deletion | Data deletion instructions URL: https://hexta.org/data-deletion |
| Terms of Service URL | https://hexta.org/terms (still marked draft; finalize before submitting) |
| App domains | hexta.org, app.hexta.org |
| Valid OAuth redirect URI | https://app.hexta.org/channels/facebook/callback |
| Webhook callback URL | https://app.hexta.org/webhooks/facebook (fields: `messages`, `message_echoes`) |
| Category / App purpose | Business and pages / Clients |
| Contact email | contact@hexta.org |
| App icon | 1024 x 1024, owner to supply |

Webhook check on the k3s deployment (2026-12-06): verify with the right token 200 and echoes the challenge in
0.45 s; wrong token 403; unsigned POST 403; correctly signed POST 200 in 0.43 s (Meta requires 200 within 20 s).

## Permissions requested

The app requests exactly `pages_show_list`, `pages_messaging` and `pages_manage_metadata`
(`services/api/internal/core/service/channel_service.go`). Meta lists the other two as dependencies of
`pages_messaging`. Each needs at least one successful API call within 30 days before submitting, its own screen
recording and its own use-case text (Meta rejects copied text).

**pages_show_list.** After the business owner logs in with Facebook from Hexta (Channels > Connect Facebook Page),
Hexta lists the Pages the owner manages so the owner can choose which Page to connect to their Hexta workspace. Only
the selected Page is stored.

**pages_manage_metadata.** When the owner connects the chosen Page, Hexta subscribes the app to that Page's webhooks
(`messages`, `message_echoes`) so new Messenger conversations reach the business's Hexta inbox. When the owner
disconnects the Page, Hexta unsubscribes and deletes the stored Page token.

**pages_messaging.** Customers message the business's Page on Messenger. Hexta shows each conversation in the
business's shared inbox, where staff read it and reply; the reply is sent to the customer through the Send API within
the 24-hour standard messaging window. An optional AI assistant drafts replies grounded in the business's own product
data; drafts wait for staff approval, and no message is sent without the business's configuration.

## Reviewer access (submission notes)

Do not give Meta a personal Facebook account; Meta tests with its own test users and Pages. Give the Hexta login:

- URL: https://app.hexta.org/login
- Account: `meta-reviewer@hexta.org`, workspace "Meta Review Shop" (already approved). The password is kept out of
  the repository; paste it into the submission notes only.
- Switch the interface to English (language selector) before testing.

Steps for the reviewer:

1. Sign in, open the "Meta Review Shop" workspace, then Channels.
2. Click Connect Facebook Page, log in with your test user and grant the permissions, then choose a test Page.
3. From another test user, send a message to that Page on Messenger. It appears in Inbox within a few seconds.
4. Open the conversation, type a reply and send it. The reply arrives in Messenger.
5. Channels > Disconnect removes the Page token and the webhook subscription.

## Screen recordings (one per permission)

1080p or better, English interface, no audio, show the Facebook login and permission grant.

1. **pages_show_list:** Channels > Connect Facebook Page > Facebook login and consent > Hexta's Page list.
2. **pages_manage_metadata:** choose a Page > connected status; send a test message and show it arriving in Inbox
   (proves the subscription); disconnect.
3. **pages_messaging:** customer message arrives in Inbox > staff reply > the reply visible in Messenger on the
   customer side. Meta also asks for the cURL call from the API Integration Helper (App Dashboard > Messenger).

## Owner checklist

- [ ] Business Verification in Meta Business Manager (required for Advanced Access).
- [ ] App settings above, icon, published Facebook Page linked to the app.
- [ ] Finalize the Terms of Service (still marked draft).
- [ ] One successful call per permission with a role user, within 30 days of submitting.
- [ ] Three recordings, use-case texts, reviewer notes; submit. Meta states a decision usually within a week.
- [ ] Switch the app to Live only after approval.

## Posting permissions (publishing, added 2026-12-08, not submitted)

With `META_PUBLISHING_ENABLED=true` the app also requests `pages_manage_posts` and `pages_read_engagement`. Turn the
flag on only for an app that has them; until approval they work for people with a role on the app. Draft use-case
texts, to rewrite in your own words before submitting:

- **pages_manage_posts.** A business owner or an authorized staff member writes a post in Hexta (text, link, photos or
  video), publishes it now or schedules it, optionally after a colleague approves it. Hexta then creates that post on
  the business's Page. Nothing is posted that a person did not write and schedule.
- **pages_read_engagement.** Required by Meta together with posting; Hexta reads the processing status of a video it
  published so it can tell the user whether the post went out.

Recording for each: connect the Page and grant posting access (Settings › Channels), write a post, publish it, show it
on the Page.
