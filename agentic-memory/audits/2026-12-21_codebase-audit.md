# Codebase Audit Report: 2026-12-21

- **Inspection Date**: 2026-12-21 09:58:34 UTC
- **Repository Root**: `/home/runner/work/Hexta/Hexta`
- **Total Findings**: 138
- **Issue Candidates Synthesized**: 7

---

## 1. Executive Summary & Health Metrics

| Category | Count | High | Medium | Low |
|---|---|---|---|---|
| `coverage` | 54 | 0 | 15 | 39 |
| `language` | 68 | 0 | 0 | 68 |
| `security` | 3 | 0 | 3 | 0 |
| `swagger` | 13 | 0 | 7 | 6 |

### Severity Breakdown
- **High Severity**: 0
- **Medium Severity**: 25
- **Low Severity**: 113

---

## 2. Issue Generation & Deduplication Actions

- SKIPPED (Duplicate): 'docs(swagger): add missing OpenAPI annotations to API controller endpoints' - Reason: Fingerprint 'f31593d3473d5e04' matches existing issue
- SKIPPED (Duplicate): 'refactor(tenant): replace temporary mock tenant IDs with dynamic token session context' - Reason: Semantic conflict with issue #7: 'feat(api): implement multi-tenant database models, service domain, and REST API'
- SKIPPED (Duplicate): 'test(coverage): implement unit test suites for critical core services' - Reason: Fingerprint '975b2fe59ab0aec2' matches existing issue
- SKIPPED (Duplicate): 'security: resolve potential hardcoded credential in redis.go' - Reason: Fingerprint '972bf9e59ceef436' matches existing issue
- SKIPPED (Duplicate): 'security: resolve potential hardcoded credential in security.go' - Reason: Fingerprint 'b8a6ecb7d4ac868d' matches existing issue
- SKIPPED (Duplicate): 'security: resolve potential hardcoded credential in en.ts' - Reason: Fingerprint '0c0605be7afca0f5' matches existing issue
- SKIPPED (Duplicate): 'chore(i18n): enforce English language rule across source code and comments' - Reason: Semantic conflict with issue #6: 'fix(web): reconcile auth token storage, synchronize JWT claims, and enforce English language rule'

---

## 3. Detailed Audit Findings

### Category: `coverage` (54 findings)

| Severity | Location | Title | Details |
|---|---|---|---|
| **MEDIUM** | `services/api/internal/core/service/messaging_attachment_commands.go` | Missing unit test suite for service messaging_attachment_commands.go | Core business logic in messaging_attachment_commands.go lacks corresponding test file messaging_attachment_commands_test.go. |
| **MEDIUM** | `services/api/internal/core/service/media_catalog.go` | Missing unit test suite for service media_catalog.go | Core business logic in media_catalog.go lacks corresponding test file media_catalog_test.go. |
| **MEDIUM** | `services/api/internal/core/service/messaging_media.go` | Missing unit test suite for service messaging_media.go | Core business logic in messaging_media.go lacks corresponding test file messaging_media_test.go. |
| **MEDIUM** | `services/api/internal/core/service/agent_settings_service.go` | Missing unit test suite for service agent_settings_service.go | Core business logic in agent_settings_service.go lacks corresponding test file agent_settings_service_test.go. |
| **MEDIUM** | `services/api/internal/core/service/messaging_query_service.go` | Missing unit test suite for service messaging_query_service.go | Core business logic in messaging_query_service.go lacks corresponding test file messaging_query_service_test.go. |
| **MEDIUM** | `services/api/internal/core/service/session_lifecycle.go` | Missing unit test suite for service session_lifecycle.go | Core business logic in session_lifecycle.go lacks corresponding test file session_lifecycle_test.go. |
| **MEDIUM** | `services/api/internal/core/service/messaging_command_service.go` | Missing unit test suite for service messaging_command_service.go | Core business logic in messaging_command_service.go lacks corresponding test file messaging_command_service_test.go. |
| **MEDIUM** | `services/api/internal/core/service/messaging_thread_routing.go` | Missing unit test suite for service messaging_thread_routing.go | Core business logic in messaging_thread_routing.go lacks corresponding test file messaging_thread_routing_test.go. |
| **MEDIUM** | `services/api/internal/core/service/review_examples.go` | Missing unit test suite for service review_examples.go | Core business logic in review_examples.go lacks corresponding test file review_examples_test.go. |
| **MEDIUM** | `services/api/internal/core/service/messaging_common.go` | Missing unit test suite for service messaging_common.go | Core business logic in messaging_common.go lacks corresponding test file messaging_common_test.go. |
| **MEDIUM** | `services/api/internal/core/service/delivery_service.go` | Missing unit test suite for service delivery_service.go | Core business logic in delivery_service.go lacks corresponding test file delivery_service_test.go. |
| **MEDIUM** | `services/api/internal/core/service/messaging_session_commands.go` | Missing unit test suite for service messaging_session_commands.go | Core business logic in messaging_session_commands.go lacks corresponding test file messaging_session_commands_test.go. |
| **MEDIUM** | `services/api/internal/core/service/messaging_proposal_commands.go` | Missing unit test suite for service messaging_proposal_commands.go | Core business logic in messaging_proposal_commands.go lacks corresponding test file messaging_proposal_commands_test.go. |
| **MEDIUM** | `services/api/internal/core/service/messaging_thread_actions.go` | Missing unit test suite for service messaging_thread_actions.go | Core business logic in messaging_thread_actions.go lacks corresponding test file messaging_thread_actions_test.go. |
| **MEDIUM** | `services/api/internal/core/service/agent_service.go` | Missing unit test suite for service agent_service.go | Core business logic in agent_service.go lacks corresponding test file agent_service_test.go. |
| **LOW** | `services/api/internal/repository/agent_sync.go` | Missing repository test coverage for agent_sync.go | Data persistence wrapper in agent_sync.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/agent_events.go` | Missing repository test coverage for agent_events.go | Data persistence wrapper in agent_events.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/bot_runtime_repository.go` | Missing repository test coverage for bot_runtime_repository.go | Data persistence wrapper in bot_runtime_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/messaging_conversation_events.go` | Missing repository test coverage for messaging_conversation_events.go | Data persistence wrapper in messaging_conversation_events.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/messaging_repository.go` | Missing repository test coverage for messaging_repository.go | Data persistence wrapper in messaging_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/messaging_turn_expiry.go` | Missing repository test coverage for messaging_turn_expiry.go | Data persistence wrapper in messaging_turn_expiry.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/connection_events.go` | Missing repository test coverage for connection_events.go | Data persistence wrapper in connection_events.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/ai_instructions_repository.go` | Missing repository test coverage for ai_instructions_repository.go | Data persistence wrapper in ai_instructions_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/workflow_repository.go` | Missing repository test coverage for workflow_repository.go | Data persistence wrapper in workflow_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/stats_repository.go` | Missing repository test coverage for stats_repository.go | Data persistence wrapper in stats_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/messaging_session_repository.go` | Missing repository test coverage for messaging_session_repository.go | Data persistence wrapper in messaging_session_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/messaging_ranges.go` | Missing repository test coverage for messaging_ranges.go | Data persistence wrapper in messaging_ranges.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/channel_events.go` | Missing repository test coverage for channel_events.go | Data persistence wrapper in channel_events.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/workspace_directory.go` | Missing repository test coverage for workspace_directory.go | Data persistence wrapper in workspace_directory.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/review_example_repository.go` | Missing repository test coverage for review_example_repository.go | Data persistence wrapper in review_example_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/workflow_models.go` | Missing repository test coverage for workflow_models.go | Data persistence wrapper in workflow_models.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/bot_playbook_repository.go` | Missing repository test coverage for bot_playbook_repository.go | Data persistence wrapper in bot_playbook_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/ingress_repository.go` | Missing repository test coverage for ingress_repository.go | Data persistence wrapper in ingress_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/delivery_repository.go` | Missing repository test coverage for delivery_repository.go | Data persistence wrapper in delivery_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/order_eligibility.go` | Missing repository test coverage for order_eligibility.go | Data persistence wrapper in order_eligibility.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/reply_repository.go` | Missing repository test coverage for reply_repository.go | Data persistence wrapper in reply_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/quick_reply_repository.go` | Missing repository test coverage for quick_reply_repository.go | Data persistence wrapper in quick_reply_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/sales_repository.go` | Missing repository test coverage for sales_repository.go | Data persistence wrapper in sales_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/agent_routing.go` | Missing repository test coverage for agent_routing.go | Data persistence wrapper in agent_routing.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/channel_repository.go` | Missing repository test coverage for channel_repository.go | Data persistence wrapper in channel_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/messaging_sessions.go` | Missing repository test coverage for messaging_sessions.go | Data persistence wrapper in messaging_sessions.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/messaging_threads.go` | Missing repository test coverage for messaging_threads.go | Data persistence wrapper in messaging_threads.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/knowledge_repository.go` | Missing repository test coverage for knowledge_repository.go | Data persistence wrapper in knowledge_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/messaging_maintenance.go` | Missing repository test coverage for messaging_maintenance.go | Data persistence wrapper in messaging_maintenance.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/bot_events.go` | Missing repository test coverage for bot_events.go | Data persistence wrapper in bot_events.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/reply_baseline_repository.go` | Missing repository test coverage for reply_baseline_repository.go | Data persistence wrapper in reply_baseline_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/stats_rollup_sql.go` | Missing repository test coverage for stats_rollup_sql.go | Data persistence wrapper in stats_rollup_sql.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/bot_tool_repository.go` | Missing repository test coverage for bot_tool_repository.go | Data persistence wrapper in bot_tool_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/agent_repository.go` | Missing repository test coverage for agent_repository.go | Data persistence wrapper in agent_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/thread_state_check.go` | Missing repository test coverage for thread_state_check.go | Data persistence wrapper in thread_state_check.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/messaging_query_repository.go` | Missing repository test coverage for messaging_query_repository.go | Data persistence wrapper in messaging_query_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/conversation_view_repository.go` | Missing repository test coverage for conversation_view_repository.go | Data persistence wrapper in conversation_view_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/agent_settings_repository.go` | Missing repository test coverage for agent_settings_repository.go | Data persistence wrapper in agent_settings_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/tenant_onboarding_repository.go` | Missing repository test coverage for tenant_onboarding_repository.go | Data persistence wrapper in tenant_onboarding_repository.go lacks unit or integration test verification. |

### Category: `language` (68 findings)

| Severity | Location | Title | Details |
|---|---|---|---|
| **LOW** | `services/bot/internal/core/service/bot_tool_service.go`:324 | Non-English comment detected in bot_tool_service.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/connector/internal/plugin/plugin.go`:129 | Non-English comment detected in plugin.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/connector/internal/plugin/facebook/graph.go`:270 | Non-English comment detected in graph.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/connector/internal/plugin/facebook/graph_test.go`:79 | Non-English comment detected in graph_test.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/config/config.go`:91 | Non-English comment detected in config.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/repository/agent_events.go`:18 | Non-English comment detected in agent_events.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/repository/agent_events.go`:19 | Non-English comment detected in agent_events.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/repository/agent_events.go`:20 | Non-English comment detected in agent_events.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/repository/messaging_repository.go`:168 | Non-English comment detected in messaging_repository.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/bootstrap/connector_outbound_integration_test.go`:164 | Non-English comment detected in connector_outbound_integration_test.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/present/http/dto/messaging.go`:245 | Non-English comment detected in messaging.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/present/http/dto/script_dto.go`:5 | Non-English comment detected in script_dto.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/present/http/dto/agent_test.go`:13 | Non-English comment detected in agent_test.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/present/http/dto/agent.go`:27 | Non-English comment detected in agent.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/present/http/dto/agent.go`:72 | Non-English comment detected in agent.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/present/http/validator/validator.go`:49 | Non-English comment detected in validator.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/present/http/validator/validator.go`:50 | Non-English comment detected in validator.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/present/http/validator/validator.go`:51 | Non-English comment detected in validator.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/present/http/validator/validator.go`:52 | Non-English comment detected in validator.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/present/http/validator/validator.go`:53 | Non-English comment detected in validator.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/present/http/validator/validator.go`:54 | Non-English comment detected in validator.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/present/http/validator/validator.go`:55 | Non-English comment detected in validator.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/present/http/validator/validator.go`:56 | Non-English comment detected in validator.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/present/http/validator/validator.go`:104 | Non-English comment detected in validator.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/present/http/validator/validator.go`:105 | Non-English comment detected in validator.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/present/http/controller/agent_controller.go`:215 | Non-English comment detected in agent_controller.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/core/types/knowledge.go`:29 | Non-English comment detected in knowledge.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/core/types/bot_playbook.go`:113 | Non-English comment detected in bot_playbook.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/core/service/messaging_attachment_commands.go`:128 | Non-English comment detected in messaging_attachment_commands.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/core/service/agent_settings_service.go`:363 | Non-English comment detected in agent_settings_service.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/core/service/knowledge_sync_service.go`:145 | Non-English comment detected in knowledge_sync_service.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/core/service/channel_service_test.go`:37 | Non-English comment detected in channel_service_test.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/core/service/review_examples.go`:26 | Non-English comment detected in review_examples.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/core/service/playbook_rules_test.go`:26 | Non-English comment detected in playbook_rules_test.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/core/service/bot_runtime_service.go`:37 | Non-English comment detected in bot_runtime_service.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/core/service/order_case_service.go`:23 | Non-English comment detected in order_case_service.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/core/service/script_service.go`:29 | Non-English comment detected in script_service.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/core/service/bot_playground_service.go`:310 | Non-English comment detected in bot_playground_service.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/core/service/bot_playground_service.go`:316 | Non-English comment detected in bot_playground_service.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/core/service/reply_script_matcher.go`:19 | Non-English comment detected in reply_script_matcher.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/core/service/bot_tool_service.go`:310 | Non-English comment detected in bot_tool_service.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/core/service/bot_agent_decisions_test.go`:13 | Non-English comment detected in bot_agent_decisions_test.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `apps/web/modules/scripts/utils.ts`:48 | Non-English comment detected in utils.ts | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `apps/web/modules/conversations/utils.ts`:135 | Non-English comment detected in utils.ts | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `apps/web/modules/conversations/utils.ts`:265 | Non-English comment detected in utils.ts | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `apps/web/modules/conversations/index.ts`:3 | Non-English comment detected in index.ts | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `apps/web/modules/conversations/index.ts`:6 | Non-English comment detected in index.ts | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `apps/web/modules/scripts/components/permissions/script-permissions-screen.tsx`:12 | Non-English comment detected in script-permissions-screen.tsx | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `apps/web/modules/conversations/services/agent-forms.ts`:1 | Non-English comment detected in agent-forms.ts | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `apps/web/modules/conversations/services/agent-forms.ts`:10 | Non-English comment detected in agent-forms.ts | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `apps/web/modules/conversations/components/agents/teams-screen.tsx`:13 | Non-English comment detected in teams-screen.tsx | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `apps/web/modules/conversations/components/agents/playbook-rule-card.tsx`:20 | Non-English comment detected in playbook-rule-card.tsx | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `apps/web/modules/conversations/components/agents/playbook-hours-field.tsx`:8 | Non-English comment detected in playbook-hours-field.tsx | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `apps/web/components/primitives/index.ts`:2 | Non-English comment detected in index.ts | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `apps/web/app/(dashboard)/tenants/[tenantId]/settings/reply-mode/page.tsx`:3 | Non-English comment detected in page.tsx | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `apps/web/app/(dashboard)/tenants/[tenantId]/settings/inboxes/page.tsx`:3 | Non-English comment detected in page.tsx | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `apps/web/lib/i18n/messages/vi.ts`:1081 | Non-English comment detected in vi.ts | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `apps/landing/components/navbar.tsx`:70 | Non-English comment detected in navbar.tsx | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `packages/shared/pkg/validator/validator.go`:47 | Non-English comment detected in validator.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `packages/shared/pkg/validator/validator.go`:48 | Non-English comment detected in validator.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `packages/shared/pkg/validator/validator.go`:49 | Non-English comment detected in validator.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `packages/shared/pkg/validator/validator.go`:50 | Non-English comment detected in validator.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `packages/shared/pkg/validator/validator.go`:51 | Non-English comment detected in validator.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `packages/shared/pkg/validator/validator.go`:52 | Non-English comment detected in validator.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `packages/shared/pkg/validator/validator.go`:53 | Non-English comment detected in validator.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `packages/shared/pkg/validator/validator.go`:54 | Non-English comment detected in validator.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `packages/shared/pkg/validator/validator.go`:104 | Non-English comment detected in validator.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `packages/shared/pkg/validator/validator.go`:105 | Non-English comment detected in validator.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |

### Category: `security` (3 findings)

| Severity | Location | Title | Details |
|---|---|---|---|
| **MEDIUM** | `services/api/internal/infrastructure/cache/redis.go`:19 | Potential hardcoded password assignment detected in redis.go | File contains pattern matching Hardcoded Password Assignment. Hardcoded credentials should never be committed. |
| **MEDIUM** | `packages/shared/kafkatransport/security.go`:27 | Potential hardcoded password assignment detected in security.go | File contains pattern matching Hardcoded Password Assignment. Hardcoded credentials should never be committed. |
| **MEDIUM** | `apps/web/lib/i18n/messages/en.ts`:1154 | Potential hardcoded password assignment detected in en.ts | File contains pattern matching Hardcoded Password Assignment. Hardcoded credentials should never be committed. |

### Category: `swagger` (13 findings)

| Severity | Location | Title | Details |
|---|---|---|---|
| **LOW** | `services/api/internal/present/http/controller/conversation_stream_controller.go`:61 | Swagger @Success in conversation_stream_controller.go should use response.Response[T] wrapper for Stream | Handler 'Stream' uses raw DTO in @Success instead of standard response.Response[T]. |
| **MEDIUM** | `services/api/internal/present/http/controller/catalog_tools_controller.go`:67 | Missing Swagger annotations on controller handler Products in catalog_tools_controller.go | Endpoint handler 'Products' is missing required @Summary or @Router annotations. |
| **MEDIUM** | `services/api/internal/present/http/controller/catalog_tools_controller.go`:81 | Missing Swagger annotations on controller handler Stock in catalog_tools_controller.go | Endpoint handler 'Stock' is missing required @Summary or @Router annotations. |
| **MEDIUM** | `services/api/internal/present/http/controller/catalog_tools_controller.go`:96 | Missing Swagger annotations on controller handler Variant in catalog_tools_controller.go | Endpoint handler 'Variant' is missing required @Summary or @Router annotations. |
| **MEDIUM** | `services/api/internal/present/http/controller/catalog_tools_controller.go`:116 | Missing Swagger annotations on controller handler Orders in catalog_tools_controller.go | Endpoint handler 'Orders' is missing required @Summary or @Router annotations. |
| **LOW** | `services/api/internal/present/http/controller/quick_reply_controller.go`:133 | Swagger @Success in quick_reply_controller.go should use response.Response[T] wrapper for DeleteQuickReply | Handler 'DeleteQuickReply' uses raw DTO in @Success instead of standard response.Response[T]. |
| **MEDIUM** | `services/api/internal/present/http/controller/workspace_directory_controller.go`:43 | Missing Swagger annotations on controller handler Scope in workspace_directory_controller.go | Endpoint handler 'Scope' is missing required @Summary or @Router annotations. |
| **MEDIUM** | `services/api/internal/present/http/controller/workspace_directory_controller.go`:58 | Missing Swagger annotations on controller handler Members in workspace_directory_controller.go | Endpoint handler 'Members' is missing required @Summary or @Router annotations. |
| **MEDIUM** | `services/api/internal/present/http/controller/workspace_directory_controller.go`:76 | Missing Swagger annotations on controller handler Status in workspace_directory_controller.go | Endpoint handler 'Status' is missing required @Summary or @Router annotations. |
| **LOW** | `services/api/internal/present/http/controller/ai_controller.go`:61 | Swagger @Success in ai_controller.go should use response.Response[T] wrapper for Converse | Handler 'Converse' uses raw DTO in @Success instead of standard response.Response[T]. |
| **LOW** | `services/api/internal/present/http/controller/auth_controller.go`:152 | Swagger @Success in auth_controller.go should use response.Response[T] wrapper for Logout | Handler 'Logout' uses raw DTO in @Success instead of standard response.Response[T]. |
| **LOW** | `services/api/internal/present/http/controller/auth_controller.go`:192 | Swagger @Success in auth_controller.go should use response.Response[T] wrapper for GoogleLogin | Handler 'GoogleLogin' uses raw DTO in @Success instead of standard response.Response[T]. |
| **LOW** | `services/api/internal/present/http/controller/auth_controller.go`:210 | Swagger @Success in auth_controller.go should use response.Response[T] wrapper for GoogleCallback | Handler 'GoogleCallback' uses raw DTO in @Success instead of standard response.Response[T]. |
