# Hexta Shared Packages (`packages/shared`)

Go module shared by the API, connector and media services: errors, logging, telemetry, validation, the Kafka event contracts and the checked-in identity and media gRPC bindings.

---

## 📦 Package Overview

| Package | Path | Description |
| :--- | :--- | :--- |
| **Errors** | [`pkg/errors`](pkg/errors) | Standardized domain error handling, HTTP status code mapping, and trace-correlated errors. |
| **Logger** | [`pkg/logger`](pkg/logger) | Production-ready Uber Zap wrapper with structured JSON output and contextual trace logging. |
| **Telemetry** | [`pkg/telemetry`](pkg/telemetry) | OpenTelemetry SDK initialization with OTLP gRPC export, Gin and gRPC tracing middleware, and a Prometheus metrics endpoint. |
| **Validator** | [`pkg/validator`](pkg/validator) | Custom validation rules (e.g., decimals, VAT tax patterns) for `go-playground/validator`. |
| **Common Utilities** | [`pkg/common`](pkg/common) | Shared casting and utility helpers. |
| **TLS client** | [`pkg/tlsclient`](pkg/tlsclient) | Verified client TLS configuration (TLS 1.2+, optional private CA file) for Kafka and Redis connections. |
| **Events** | [`events`](events) | One Go file per Kafka event (messaging, delivery, publishing, agent, catalog, order), with its validation. [`events/catalog`](events/catalog) lists every event with its single topic; the catalog test checks the topics are provisioned in the Compose files. |
| **Kafka transport** | [`kafkatransport`](kafkatransport) | Kafka connection and security settings (SASL, TLS) shared by the producers and consumers; transport only. |
| **Protobuf bindings** | [`proto`](proto) / [`gen/go`](gen/go) | Identity v1 definitions and generated Go code, plus the generated media v1 bindings (the media contract itself is in the root `proto/`). |

---

## 🚀 Installation & Usage

### 1. Error Handling (`pkg/errors`)
Provides a consistent `*errors.Error` type used across service and repository layers.

```go
import "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"

// Initialize package with service name and context trace ID key at startup
errors.Init("api-service", "trace_id")

// Return structured domain errors
func (s *userService) FindByID(ctx context.Context, id string) (*User, error) {
    user, err := s.repo.FindByID(ctx, id)
    if err != nil {
        return nil, errors.ErrNotFound(ctx, "User", "not found")
    }
    return user, nil
}
```

### 2. Structured Logging (`pkg/logger`)
Wraps Uber Zap with support for contextual logging (extracting trace IDs from OpenTelemetry spans):

```go
import "github.com/TruongHoang2004/Hexta/packages/shared/pkg/logger"

// Create a production or development logger
log := logger.NewLogger(logger.LoggerOption{
    IsProd: true, // JSON in prod, console encoder in dev
})

// Standard logging
log.Info("Service started on port %d", 8080)

// Context-aware logging (includes trace_id from OTel span if present)
log.InfoC(ctx, "Processed transaction successfully")
```

### 3. OpenTelemetry Tracing (`pkg/telemetry`)
Initializes the OpenTelemetry TracerProvider and registers trace context propagation:

```go
import (
    "context"
    "github.com/TruongHoang2004/Hexta/packages/shared/pkg/telemetry"
)

func main() {
    ctx := context.Background()
    tp, err := telemetry.InitTracer(ctx, "api-service")
    if err != nil {
        log.Fatalf("failed to initialize tracer: %v", err)
    }
    defer tp.Shutdown(ctx)
}
```

### 4. Custom Request Validation (`pkg/validator`)
Extends `go-playground/validator/v10` with custom types and domain validations:

```go
import (
    "github.com/TruongHoang2004/Hexta/packages/shared/pkg/validator"
    "github.com/gin-gonic/gin/binding"
)

func SetupValidator(log *logger.Logger) {
    v := validator.NewValidator()
    validator.RegisterDecimalTypeFunc(v)
    validator.RegisterValidations(v, log)
}
```

---

## 🧪 Testing

Run the tests of all shared packages (from `packages/shared`, or from the repository root with the path below):

```bash
go test ./...
go test ./packages/shared/...
```

---

## 🔗 Repository & Contributing

This library is part of the [Hexta monorepo](https://github.com/TruongHoang2004/Hexta).
When introducing modifications or new shared utilities:
1. Use English identifiers and documentation, and add tests (`*_test.go`).
2. Do not import service internals or put business rules here; keep this module to reusable helpers and contracts.
3. A new Kafka event gets its own file, one topic and a line in `events/catalog`; see [`AGENTS.md`](AGENTS.md).
