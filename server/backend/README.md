# Central Attendance Backend (Go Clean Architecture + PostgreSQL)

Written in Go with **Clean Architecture / Ports & Adapters** and backed by **PostgreSQL**.

## Architecture Structure

```text
server/backend/
├── main.go                                 # Composition Root (Dependency Injection)
└── internal/
    ├── config/                             # Runtime & Database configuration (.env)
    │   └── config.go
    ├── entity/                             # Core Business Entities (Domain models & errors)
    │   ├── admin.go
    │   ├── attendance.go
    │   ├── device.go
    │   ├── enrollment.go
    │   ├── errors.go
    │   ├── meeting.go
    │   ├── settings.go
    │   └── user.go
    ├── repository/                         # Repository Interfaces (Contracts between layers)
    │   └── repositories.go
    ├── usecase/                            # Business Rules & Use Cases
    │   ├── attendance_usecase.go
    │   ├── audit_usecase.go
    │   ├── auth_usecase.go
    │   ├── device_usecase.go
    │   ├── enrollment_usecase.go
    │   ├── meeting_usecase.go
    │   ├── settings_usecase.go
    │   ├── sync_usecase.go
    │   └── user_usecase.go
    ├── delivery/
    │   └── http/                           # HTTP Web API Layer (Gin Router, Middlewares, Handlers)
    │       ├── router.go
    │       ├── middleware.go
    │       ├── ratelimit_middleware.go
    │       ├── attendance_handler.go
    │       ├── auth_device_handler.go
    │       ├── enrollment_audit_handler.go
    │       ├── meeting_handler.go
    │       ├── realtime_handler.go
    │       ├── settings_handler.go
    │       ├── sync_handler.go
    │       └── user_handler.go
    └── infrastructure/
        ├── auth/
        │   ├── hasher/                     # Bcrypt & SHA-256 password/API-key hashing
        │   │   └── hasher.go
        │   └── token/                      # JWT authentication tokens
        │       └── token.go
        ├── database/
        │   └── postgres/                   # PostgreSQL Repository implementations (pgx/v5)
        │       ├── db.go
        │       ├── admin_device_repo.go
        │       ├── attendance_repo.go
        │       ├── enrollment_audit_repo.go
        │       ├── meeting_repo.go
        │       ├── settings_repo.go
        │       └── user_repo.go
        └── util/
            ├── broker/                     # In-memory SSE event broker
            │   └── broker.go
            └── ratelimit/                  # In-memory token bucket rate limiter
                └── limiter.go
```

## How to Build and Run

## Admin session security

- Access tokens are short-lived (15 minutes) and held only in the dashboard's JavaScript memory.
- Refresh tokens are opaque, rotated on refresh, and stored as hashes in PostgreSQL. The browser receives the raw refresh token only in an `HttpOnly`, `SameSite=Strict` cookie.
- Sessions expire after 15 minutes without user interaction and have a 7-day absolute lifetime. Ordinary background polling does not extend the idle timeout.
- Logging out revokes the server-side session. The refresh cookie is marked `Secure` when requests arrive over HTTPS.
- Use HTTPS for production deployments. On plain HTTP, browsers cannot protect cookies with the `Secure` attribute.

### Configuration (.env)
Copy `.env.example` to `.env`:
```bash
cp .env.example .env
```

### Run directly
```bash
go run main.go
# or
go run .
```

### Build Binary
```bash
go build -o bin/server main.go
./bin/server
```

### Run Tests
```bash
go test ./...
```
