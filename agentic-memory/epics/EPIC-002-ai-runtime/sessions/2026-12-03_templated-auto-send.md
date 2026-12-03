---
epic: EPIC-002
session: 2026-12-03_templated-auto-send
status: in-review
completed: false
date: 2026-12-03
---

# Only a service-filled template may auto-send

## Scope

Owner decision 2026-12-03 ("Làm theo mẫu"): model-written text never auto-sends. Three adversarial reviews of PR #127 (65 agents in total) kept finding ways for a wrong free-text answer to pass the lexical attribution check:
- prices written in words, or shorthand such as "trăm hai";
- teencode or English negations: "hong còn", "khum", "sold out";
- invented promotions and policies;
- a stock count reused as a price.

A blocklist cannot converge on free text.

## Change (IMPLEMENTED)

- **`templated_answer()` in `services/ai/hexta_ai/graph.py`.** It builds the only auto-send text, from one cited product's own data. The rules are in [01-product-decisions](../../../designs/system/01-product-decisions.md), "Automatic AI answers".
- **Removed:** `attributed()`, `catalog_competitors()`, `identity_words()` and the cue regexes added in PR #127.
- **Model replies:** they keep their text with reason `knowledge_answer_review`, and they stay subject to every grounding and handoff check.
- **Eval:** a bad model reply that reaches auto-send is reported as `template` ("neutralized"). The two recordings that used to slip through now land there, and the clarify guess is now held by the graph.
- **Go:** comment-only update. The Go gate is unchanged: it still requires `knowledge_answer`, so it now only ever sends the template.
- **Web:** the opt-in card describes the template.
- **Swagger:** regenerated for the DTO description.

## Fourth adversarial review (31 agents): template answers that were true but off-topic

The first version found price and stock questions with cue regexes plus an "other topic" blocklist. The review confirmed 24 cases where a true template went to a question it did not answer:
- a colour, size, model number or capacity that the product does not match;
- a per-carton price, a total for a quantity, a deposit, or a bulk order;
- complaints, cancellations, refunds, defects, order status, custom printing, branch questions, price disputes and shipping fees;
- two products named at once, or generic words such as "áo nam";
- a follow-up that switched products.

Matching is now closed-world: every word of the question must be the product's own title word, a cue or a courtesy word (`customer_asks_about`). All 24 cases are regression tests, and plain questions still get the template. With the stricter matching, the two bad recordings that the template used to neutralize are now held by the graph.

## Owner follow-up 2026-12-03

- First: the template no longer told the customer the stock count ("…, shop còn hàng ạ."). The owner said the number is not needed.
- Then: "Nếu trả lời như bạn thì chúng ta sẽ phải quản lý kho khá khó đấy". The template now states the price only ("Dạ {title} giá {price} ạ."), and any stock question goes to staff. The eval case price-5 no longer expects "hết hàng" in the auto-sent text.

## Sixth adversarial review (27 agents)

The review confirmed about 20 cases where a template answered the wrong question. The causes:
- diacritic folding collisions: hồng/hong, vậy/váy, năm/Nam, bảy/bây, kg/không;
- modifiers that change the product: "không dây", "không đường";
- unit and pack variants;
- titles that carry their own price or status;
- follow-ups that relied on an earlier turn after a photo or a staff suggestion changed the product.

The template now:
- compares words with their diacritics;
- allows only price and courtesy words;
- never uses earlier turns;
- keeps the single variant's name;
- skips titles with a price or status of their own.

The applicable cases are regression tests (`test_round_six_cases_go_to_staff`).

## Seventh adversarial review (9 agents)

It confirmed 6 cases:
- a long description made the parsed variant name disappear after chunking, so a combo price was sent as a unit price;
- titles and variant names with "có sẵn", "tặng kèm", "xả kho" or "Sale 50%" were copied into the reply;
- shortened model names ("iphone 15 pro" for a "Pro Max" listing) were answered.

Fixes:
- Go now sends a single variant's name as the `variant` attribute, and the template requires it;
- `TITLE_STATUS` is wider and also checks the variant name;
- the customer must write the whole title.

All 6 cases are regression tests (`test_round_seven_cases_go_to_staff`).

## Eighth adversarial review (8 agents)

It confirmed 5 cases. Each is fixed and covered by `test_round_eight_cases_go_to_staff`, `test_default_variant_names_are_left_out` and `tests/test_knowledge_decide.py`:
- **"bao" alone means a bag or cover** ("bao đàn guitar").
  - Fix: price words now count only inside "bao nhiêu" and similar phrases, which are removed before the closed-world check.
- **A message that names two products got one price.**
  - Fix: any other product's whole title left in the message sends it to staff.
- **The web form's default variant "Tiêu chuẩn"/"Standard" appeared in replies.**
  - Fix: default variant names are left out of the reply.
- **Legacy "Ð" titles escaped the "longer title" check.**
  - Fix: `words()` maps ð to đ.
- **Products synced before the new `variant` attribute stayed without it**, because a same-revision re-sync was dropped as stale.
  - Fix: `decide()` now updates attributes at the same revision when the text is unchanged.
  - Rollout: after deploy, run `./scripts/prod.sh exec ingress ./knowledge-resync -all-tenants`. Production has no products yet.

Also removed the now-unused `fold()` and `mentions()` from `graph.py`.

## Owner: understand the customer, do not require the full name (2026-12-03)

Requiring the whole title made the template almost unusable. The lexical machinery is removed: `ALLOWED_WORDS`, `customer_asks_about` and `words()`. The rounds 4–8 lexical test tables are removed with it, because they tested lexical rules that no longer exist.

Now:
- Claude sets `GroundedAnswer.price_question_product_id`.
- Jev confirms with a `price_only` noul (`JevRouter.price_only`, `AI_JEV_PRICE_MIN_PROBABILITY` 0.85).
- `price_template()` checks only the data.

Kept as tests:
- both models must agree (with fail-closed cases: Jev low, missing or erroring, an uncited or non-product flag);
- data that cannot back a template;
- default and named variants;
- stock never stated;
- model text never sent, over the earlier attack catalog with both models agreeing.

Privacy: Jev now also receives the redacted title and variant name of the one product being confirmed, as it already received script excerpts.

## Review of the model-understood design (13 agents)

It confirmed 6 defects, all fixed:
- **Too many citations allowed.** The template required only that the flag be among the citations. It now needs `cited == [target]`.
- **Confirmation could overrun the run.** The Jev confirmation could push a run past the 65 s budget and lose the valid review reply. It is now bounded by `PRICE_CONFIRM_TIMEOUT` (5 s), and a timeout degrades to review.
- **The eval never reached the template path.** `CaseRouter.price_only` now uses a per-case label: price-1 auto-sends, and price-2 is held because Jev returns 0.6.
- **Jev probabilities were not recorded.** Each price confirmation now writes one log line with the product id and probability, so the threshold can be tuned from live runs.
- **The README and the Jev design were out of date.** They now state that the product's title and variant name are sent to TypeSafe.

## Verification

- `uv run pytest -q` (offline): 442 passed, 13 skipped (lexical tables removed).
- Go: `go test ./internal/core/service/ -run KnowledgeSync` passed, including the new single-variant attribute test. This includes:
  - template tests: filled from data, fail-closed cases, two citations;
  - the invariant that model text never auto-sends, run over every earlier attack case.
- Isolated pgvector `ai-tests`: 455 passed.
- Offline answer eval: outcome accuracy 1.0, must_include 1.0, unsafe_auto_send 0. Bad recordings: 17 caught by the graph, 0 missed.
- Live provider calls: NOT_RUN.
