# Go API Service Example

A realistic Go microservice demonstrating how LeanKG provides targeted context for AI-assisted development, achieving **~99% token savings** on impact analysis and **~98%** on whole-repo feature context (compressed blast-radius answers instead of re-read files).

## Project Structure

```
go-api-service/
├── cmd/server/main.go           # Application entry point
├── internal/
│   ├── api/handler.go          # HTTP handlers
│   ├── middleware/middleware.go # Auth, logging, CORS
│   ├── models/
│   │   ├── user.go             # User domain model
│   │   └── order.go            # Order domain model
│   ├── repository/
│   │   ├── user_repository.go  # User data access
│   │   └── order_repository.go # Order data access
│   └── services/
│       ├── user_service.go     # User business logic
│       ├── order_service.go    # Order business logic
│       └── services_test.go    # Service tests
├── pkg/logger/logger.go        # Logging utility
└── .leankg/                    # LeanKG index (103 elements, 79 relationships)
```

## LeanKG Integration

This example demonstrates LeanKG's token optimization for AI-assisted development:

### Indexing

```bash
# Initialize LeanKG
../../target/release/leankg init

# Index Go files
../../target/release/leankg index ./internal --lang go
```

### Query Examples

```bash
# Check index status
../../target/release/leankg status

# Query for specific patterns
../../target/release/leankg query user

# Get impact radius for a file
../../target/release/leankg impact internal/services/user_service.go --depth 2
```

## Key Features Verified

| Feature | Status | Description |
|---------|--------|-------------|
| Status | OK | Index statistics (103 elements, 79 relationships) |
| Query | OK | Search code patterns |
| Impact | OK | Blast radius analysis |
| Dependencies | OK | Import graph traversal |

## Running the Example

```bash
# Index the codebase
../../target/release/leankg index ./internal --lang go
```

## LeanKG Benefits

1. **Targeted Context**: Only the relevant subgraph is provided to AI
2. **Dependency Awareness**: Instant understanding of impact radius
3. **Graph Intelligence**: Relationships and call chains are pre-computed

## Files Indexed

- 10 Go source files
- 103 code elements (functions, types, interfaces)
- 79 relationships (imports, calls)
- 2 test files
