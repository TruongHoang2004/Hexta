# Codebase Audit Report: 2026-11-30

- **Inspection Date**: 2026-11-30 12:48:10 UTC
- **Repository Root**: `/home/runner/work/Hexta/Hexta`
- **Total Findings**: 63
- **Issue Candidates Synthesized**: 5

---

## 1. Executive Summary & Health Metrics

| Category | Count | High | Medium | Low |
|---|---|---|---|---|
| `coverage` | 23 | 0 | 8 | 15 |
| `language` | 33 | 0 | 0 | 33 |
| `security` | 2 | 0 | 2 | 0 |
| `swagger` | 5 | 0 | 0 | 5 |

### Severity Breakdown
- **High Severity**: 0
- **Medium Severity**: 10
- **Low Severity**: 53

---

## 2. Issue Generation & Deduplication Actions

- SKIPPED (Duplicate): 'refactor(tenant): replace temporary mock tenant IDs with dynamic token session context' - Reason: Semantic conflict with issue #7: 'feat(api): implement multi-tenant database models, service domain, and REST API'
- SKIPPED (Duplicate): 'test(coverage): implement unit test suites for critical core services' - Reason: Fingerprint '975b2fe59ab0aec2' matches existing issue
- SKIPPED (Duplicate): 'security: resolve potential hardcoded credential in en.ts' - Reason: Fingerprint '0c0605be7afca0f5' matches existing issue
- SKIPPED (Duplicate): 'security: resolve potential hardcoded credential in init-db.sh' - Reason: Fingerprint 'ff6e24a226c59204' matches existing issue
- SKIPPED (Duplicate): 'chore(i18n): enforce English language rule across source code and comments' - Reason: Semantic conflict with issue #6: 'fix(web): reconcile auth token storage, synchronize JWT claims, and enforce English language rule'

---

## 3. Detailed Audit Findings

### Category: `coverage` (23 findings)

| Severity | Location | Title | Details |
|---|---|---|---|
| **MEDIUM** | `services/api/internal/core/service/messaging_query_service.go` | Missing unit test suite for service messaging_query_service.go | Core business logic in messaging_query_service.go lacks corresponding test file messaging_query_service_test.go. |
| **MEDIUM** | `services/api/internal/core/service/messaging_common.go` | Missing unit test suite for service messaging_common.go | Core business logic in messaging_common.go lacks corresponding test file messaging_common_test.go. |
| **MEDIUM** | `services/api/internal/core/service/reply_turn_helpers.go` | Missing unit test suite for service reply_turn_helpers.go | Core business logic in reply_turn_helpers.go lacks corresponding test file reply_turn_helpers_test.go. |
| **MEDIUM** | `services/api/internal/core/service/messaging_proposal_commands.go` | Missing unit test suite for service messaging_proposal_commands.go | Core business logic in messaging_proposal_commands.go lacks corresponding test file messaging_proposal_commands_test.go. |
| **MEDIUM** | `services/api/internal/core/service/messaging_command_service.go` | Missing unit test suite for service messaging_command_service.go | Core business logic in messaging_command_service.go lacks corresponding test file messaging_command_service_test.go. |
| **MEDIUM** | `services/api/internal/core/service/delivery_service.go` | Missing unit test suite for service delivery_service.go | Core business logic in delivery_service.go lacks corresponding test file delivery_service_test.go. |
| **MEDIUM** | `services/api/internal/core/service/messaging_session_commands.go` | Missing unit test suite for service messaging_session_commands.go | Core business logic in messaging_session_commands.go lacks corresponding test file messaging_session_commands_test.go. |
| **MEDIUM** | `services/api/internal/core/service/reply_settings_service.go` | Missing unit test suite for service reply_settings_service.go | Core business logic in reply_settings_service.go lacks corresponding test file reply_settings_service_test.go. |
| **LOW** | `services/api/internal/repository/workflow_repository.go` | Missing repository test coverage for workflow_repository.go | Data persistence wrapper in workflow_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/messaging_repository.go` | Missing repository test coverage for messaging_repository.go | Data persistence wrapper in messaging_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/messaging_turn_expiry.go` | Missing repository test coverage for messaging_turn_expiry.go | Data persistence wrapper in messaging_turn_expiry.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/reply_repository.go` | Missing repository test coverage for reply_repository.go | Data persistence wrapper in reply_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/workflow_models.go` | Missing repository test coverage for workflow_models.go | Data persistence wrapper in workflow_models.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/tenant_onboarding_repository.go` | Missing repository test coverage for tenant_onboarding_repository.go | Data persistence wrapper in tenant_onboarding_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/messaging_session_repository.go` | Missing repository test coverage for messaging_session_repository.go | Data persistence wrapper in messaging_session_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/conversation_view_repository.go` | Missing repository test coverage for conversation_view_repository.go | Data persistence wrapper in conversation_view_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/channel_repository.go` | Missing repository test coverage for channel_repository.go | Data persistence wrapper in channel_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/knowledge_repository.go` | Missing repository test coverage for knowledge_repository.go | Data persistence wrapper in knowledge_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/sales_repository.go` | Missing repository test coverage for sales_repository.go | Data persistence wrapper in sales_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/ingress_repository.go` | Missing repository test coverage for ingress_repository.go | Data persistence wrapper in ingress_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/messaging_query_repository.go` | Missing repository test coverage for messaging_query_repository.go | Data persistence wrapper in messaging_query_repository.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/messaging_conversation_events.go` | Missing repository test coverage for messaging_conversation_events.go | Data persistence wrapper in messaging_conversation_events.go lacks unit or integration test verification. |
| **LOW** | `services/api/internal/repository/delivery_repository.go` | Missing repository test coverage for delivery_repository.go | Data persistence wrapper in delivery_repository.go lacks unit or integration test verification. |

### Category: `language` (33 findings)

| Severity | Location | Title | Details |
|---|---|---|---|
| **LOW** | `services/api/internal/bootstrap/connector_outbound_integration_test.go`:172 | Non-English comment detected in connector_outbound_integration_test.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/present/http/dto/script_dto.go`:5 | Non-English comment detected in script_dto.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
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
| **LOW** | `services/api/internal/core/service/reply_mode_decisions_test.go`:16 | Non-English comment detected in reply_mode_decisions_test.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/core/service/script_service.go`:29 | Non-English comment detected in script_service.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/core/service/reply_script_matcher.go`:19 | Non-English comment detected in reply_script_matcher.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/core/service/order_case_service.go`:23 | Non-English comment detected in order_case_service.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `services/api/internal/core/types/knowledge.go`:20 | Non-English comment detected in knowledge.go | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `apps/landing/components/navbar.tsx`:70 | Non-English comment detected in navbar.tsx | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `apps/web/components/primitives/index.ts`:2 | Non-English comment detected in index.ts | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `apps/web/modules/conversations/index.ts`:5 | Non-English comment detected in index.ts | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `apps/web/modules/conversations/utils.ts`:181 | Non-English comment detected in utils.ts | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `apps/web/modules/scripts/utils.ts`:48 | Non-English comment detected in utils.ts | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
| **LOW** | `apps/web/modules/scripts/components/permissions/script-permissions-screen.tsx`:12 | Non-English comment detected in script-permissions-screen.tsx | GEMINI.md Rule 1 mandates English exclusively for all code, comments, and docs. |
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

### Category: `security` (2 findings)

| Severity | Location | Title | Details |
|---|---|---|---|
| **MEDIUM** | `apps/web/lib/i18n/messages/en.ts`:873 | Potential hardcoded password assignment detected in en.ts | File contains pattern matching Hardcoded Password Assignment. Hardcoded credentials should never be committed. |
| **MEDIUM** | `infrastructure/prod/init-db.sh`:13 | Potential hardcoded password assignment detected in init-db.sh | File contains pattern matching Hardcoded Password Assignment. Hardcoded credentials should never be committed. |

### Category: `swagger` (5 findings)

| Severity | Location | Title | Details |
|---|---|---|---|
| **LOW** | `services/api/internal/present/http/controller/auth_controller.go`:152 | Swagger @Success in auth_controller.go should use response.Response[T] wrapper for Logout | Handler 'Logout' uses raw DTO in @Success instead of standard response.Response[T]. |
| **LOW** | `services/api/internal/present/http/controller/auth_controller.go`:192 | Swagger @Success in auth_controller.go should use response.Response[T] wrapper for GoogleLogin | Handler 'GoogleLogin' uses raw DTO in @Success instead of standard response.Response[T]. |
| **LOW** | `services/api/internal/present/http/controller/auth_controller.go`:210 | Swagger @Success in auth_controller.go should use response.Response[T] wrapper for GoogleCallback | Handler 'GoogleCallback' uses raw DTO in @Success instead of standard response.Response[T]. |
| **LOW** | `services/api/internal/present/http/controller/conversation_stream_controller.go`:61 | Swagger @Success in conversation_stream_controller.go should use response.Response[T] wrapper for Stream | Handler 'Stream' uses raw DTO in @Success instead of standard response.Response[T]. |
| **LOW** | `services/api/internal/present/http/controller/ai_controller.go`:61 | Swagger @Success in ai_controller.go should use response.Response[T] wrapper for Converse | Handler 'Converse' uses raw DTO in @Success instead of standard response.Response[T]. |
