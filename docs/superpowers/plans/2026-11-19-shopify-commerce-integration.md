# Shopify Commerce Integration Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 멀티테넌트 Shopify OAuth 연결, 상품 조회·검색, 주문 조회, webhook 및 reconciliation을 제공하는 Go API와 worker를 구축한다.

**Architecture:** HTTP API와 worker는 하나의 Go module에서 공통 application/domain package를 사용한다. PostgreSQL이 tenant 격리, 로컬 조회 모델, webhook inbox, `FOR UPDATE SKIP LOCKED` 기반 job queue를 담당하며 Shopify GraphQL Admin API는 provider adapter 뒤에 둔다. 모든 tenant 데이터 접근은 transaction-local tenant context와 RLS를 통과한다.

**Tech Stack:** Go 1.27, `net/http`, `github.com/go-chi/chi/v5`, `github.com/jackc/pgx/v5`, `github.com/golang-jwt/jwt/v5`, `github.com/shopspring/decimal`, PostgreSQL 16+, `github.com/pressly/goose/v3`, `github.com/testcontainers/testcontainers-go`, Shopify GraphQL Admin API 2026-10, Docker Compose.

---

## 구현 범위와 파일 구조

```text
cmd/api/main.go                         API composition root
cmd/worker/main.go                      worker composition root
internal/app/app.go                     dependency wiring
internal/config/config.go               environment validation
internal/auth/jwt.go                    JWT verification and tenant claims
internal/httpapi/router.go              route registration and middleware
internal/httpapi/respond.go             JSON success/error responses
internal/httpapi/connections.go         OAuth and connection handlers
internal/httpapi/products.go            product query/refresh handlers
internal/httpapi/orders.go              order query/refresh handlers
internal/httpapi/webhooks.go            Shopify webhook endpoint
internal/commerce/model.go              normalized domain models
internal/commerce/capability.go         capability identifiers and checks
internal/commerce/ports.go              provider interfaces
internal/commerce/errors.go             stable application errors
internal/connection/service.go          connection lifecycle
internal/catalog/service.go             product queries and refresh
internal/order/service.go               order queries and refresh
internal/syncjob/service.go             job creation, claiming, retry
internal/syncjob/worker.go              job dispatch loop
internal/webhook/service.go             inbox and event dispatch
internal/provider/registry.go           provider selection
internal/provider/shopify/client.go     signed Shopify GraphQL client
internal/provider/shopify/oauth.go      OAuth URL and token exchange
internal/provider/shopify/catalog.go    product GraphQL mapping
internal/provider/shopify/order.go      order GraphQL mapping
internal/provider/shopify/webhook.go    HMAC and topic parsing
internal/store/postgres/*.go            repositories and tenant transactions
internal/store/migrations/*.sql         schema, indexes, RLS policies
internal/secret/store.go                token encryption port
internal/secret/aesgcm.go               local envelope implementation
internal/observability/log.go           redacted structured logging
internal/testsupport/*.go               fixtures, DB and auth helpers
api/openapi.yaml                        public REST contract
deploy/docker-compose.yml               local PostgreSQL and services
Dockerfile                              reproducible API/worker image
.github/workflows/ci.yml                lint, test, integration and build
```

## Task 1: Go module, executable skeleton, and quality gates

**Files:**
- Create: `go.mod`
- Create: `cmd/api/main.go`
- Create: `cmd/worker/main.go`
- Create: `internal/config/config.go`
- Create: `internal/config/config_test.go`
- Create: `.golangci.yml`
- Create: `Makefile`
- Create: `.gitignore`

- [ ] **Step 1: Initialize the module and dependencies**

Run:

```bash
go mod init github.com/jb-private/ecommerce-api
go get github.com/go-chi/chi/v5 github.com/golang-jwt/jwt/v5 github.com/jackc/pgx/v5/pgxpool github.com/shopspring/decimal github.com/pressly/goose/v3
go get -tool github.com/golangci/golangci-lint/v2/cmd/golangci-lint
```

Expected: `go.mod` declares `go 1.27.0` and all dependencies resolve.

- [ ] **Step 2: Write failing configuration tests**

Create `internal/config/config_test.go` with table tests that require `DATABASE_URL`, `PUBLIC_BASE_URL`, `JWT_HS256_SECRET`, `TOKEN_KEK_BASE64`, `SHOPIFY_CLIENT_ID`, and `SHOPIFY_CLIENT_SECRET`, and reject a non-HTTPS public URL outside `APP_ENV=development`.

```go
func TestLoadRejectsMissingDatabaseURL(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	t.Setenv("DATABASE_URL", "")
	_, err := Load()
	if !errors.Is(err, ErrMissingDatabaseURL) { t.Fatalf("got %v", err) }
}
```

- [ ] **Step 3: Verify the tests fail**

Run: `go test ./internal/config -run TestLoad -v`

Expected: FAIL because `Load` and error values do not exist.

- [ ] **Step 4: Implement strict configuration loading**

`Config` must include HTTP address, DB URL, public base URL, JWT secret, base64-decoded 32-byte token KEK, Shopify credentials, Shopify API version fixed to `2026-10`, worker concurrency, job poll interval, and stale thresholds. Return sentinel errors for missing or invalid values; never log secret values.

- [ ] **Step 5: Add executable lifecycle skeletons**

Both commands load config, create a signal-aware context with `signal.NotifyContext`, and exit non-zero on startup error. `cmd/api` starts `http.Server` with explicit read-header, read, write, and idle timeouts. `cmd/worker` uses a minimal no-op `run(context.Context, Config) error` that exits cleanly; Task 10 replaces it with the real worker loop.

- [ ] **Step 6: Add repeatable quality commands**

`Makefile` targets:

```make
fmt:
	go fmt ./...
lint:
	go tool golangci-lint run ./...
test:
	go test -race ./...
build:
	go build ./cmd/api ./cmd/worker
```

- [ ] **Step 7: Verify and commit**

Run: `make fmt lint test build`

Expected: all commands pass.

```bash
git add go.mod go.sum cmd internal/config .golangci.yml Makefile .gitignore
git commit -m "build: initialize Go API and worker"
```

## Task 2: Stable errors, JWT authentication, and HTTP foundation

**Files:**
- Create: `internal/commerce/errors.go`
- Create: `internal/auth/jwt.go`
- Create: `internal/auth/jwt_test.go`
- Create: `internal/httpapi/respond.go`
- Create: `internal/httpapi/router.go`
- Create: `internal/httpapi/router_test.go`

- [ ] **Step 1: Write JWT middleware tests**

Cover valid HS256 tokens with `sub`, `tenant_id`, `roles`, `iss`, `aud`, and `exp`; reject missing tenant claims, expired tokens, wrong audience, wrong issuer, `alg=none`, and non-HS256 algorithms.

```go
func TestMiddlewareAddsVerifiedPrincipal(t *testing.T) {
	token := signToken(t, Claims{TenantID: tenantID, Roles: []string{"tenant_admin"}})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	// wrapped handler asserts PrincipalFromContext(req.Context()).TenantID.
}
```

- [ ] **Step 2: Run the test and observe failure**

Run: `go test ./internal/auth -v`

Expected: FAIL because verifier and middleware are undefined.

- [ ] **Step 3: Implement fail-closed JWT verification**

Only accept HS256, validate issuer and audience from config, require `tenant_id`, and expose `PrincipalFromContext`. Add `RequireRole("tenant_admin")` for install, disconnect, capability changes, and manual full sync.

- [ ] **Step 4: Define stable application errors and response shape**

Implement typed errors for every design code. `respond.Error` maps them to HTTP status and emits:

```json
{"error":{"code":"FORBIDDEN","message":"요청 권한이 없습니다.","retryable":false,"request_id":"req_123"}}
```

Do not serialize wrapped provider messages.

- [ ] **Step 5: Test router security and request IDs**

Verify protected routes return `401`, admin routes return `403`, request IDs are generated or preserved from a valid inbound header, and `/health/live` remains public.

- [ ] **Step 6: Verify and commit**

Run: `go test -race ./internal/auth ./internal/httpapi`

Expected: PASS.

```bash
git add internal/auth internal/httpapi internal/commerce/errors.go
git commit -m "feat: add tenant JWT authentication and API errors"
```

## Task 3: PostgreSQL schema, RLS, and tenant transaction boundary

**Files:**
- Create: `internal/store/migrations/00001_core.sql`
- Create: `internal/store/migrations/00002_rls.sql`
- Create: `internal/store/postgres/db.go`
- Create: `internal/store/postgres/tenant_tx.go`
- Create: `internal/store/postgres/tenant_tx_integration_test.go`
- Create: `internal/testsupport/postgres.go`
- Create: `deploy/docker-compose.yml`

- [ ] **Step 1: Write the RLS integration test first**

Use Testcontainers PostgreSQL 16. Insert two tenants and products as the migration owner, then execute application-role transactions with different `app.tenant_id` values. Assert tenant A cannot select or update tenant B rows. Also assert querying without tenant context fails instead of returning all rows.

- [ ] **Step 2: Run the integration test and observe failure**

Run: `go test -tags=integration ./internal/store/postgres -run TestTenantRLS -v`

Expected: FAIL because migrations and tenant transactions do not exist.

- [ ] **Step 3: Create the complete schema**

`00001_core.sql` creates UUID extension support, enums/check constraints, and all design tables: `tenants`, `commerce_connections`, `provider_capabilities`, `products`, `product_variants`, `orders`, `order_items`, `webhook_inbox`, `sync_jobs`, and `audit_logs`. Use `NUMERIC(20,4)` for money, `JSONB` for payloads, UTC `TIMESTAMPTZ`, and unique indexes on `(tenant_id, connection_id, external_id)`.

Add partial unique indexes preventing more than one active refresh job per resource and more than one active initial/reconciliation job per connection and resource type.

- [ ] **Step 4: Add RLS policies and a non-bypass application role**

`00002_rls.sql` enables and forces RLS for every tenant-owned table. Policies compare `tenant_id` to `current_setting('app.tenant_id', true)::uuid`. The runtime DB user must not own tables and must not have `BYPASSRLS`.

- [ ] **Step 5: Implement tenant transaction helper**

```go
func (db *DB) WithinTenant(ctx context.Context, tenantID uuid.UUID, fn func(pgx.Tx) error) error {
	tx, err := db.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil { return err }
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "select set_config('app.tenant_id', $1, true)", tenantID.String()); err != nil { return err }
	if err = fn(tx); err != nil { return err }
	return tx.Commit(ctx)
}
```

Reject zero UUID before opening a transaction.

- [ ] **Step 6: Verify migrations and isolation**

Run: `go test -race -tags=integration ./internal/store/postgres -v`

Expected: PASS, including the cross-tenant denial assertions.

- [ ] **Step 7: Commit**

```bash
git add internal/store internal/testsupport deploy/docker-compose.yml
git commit -m "feat: add PostgreSQL schema and tenant RLS"
```

## Task 4: Commerce domain, capability registry, and repositories

**Files:**
- Create: `internal/commerce/model.go`
- Create: `internal/commerce/capability.go`
- Create: `internal/commerce/ports.go`
- Create: `internal/provider/registry.go`
- Create: `internal/provider/registry_test.go`
- Create: `internal/store/postgres/connection_repository.go`
- Create: `internal/store/postgres/catalog_repository.go`
- Create: `internal/store/postgres/order_repository.go`
- Create: `internal/store/postgres/repository_integration_test.go`

- [ ] **Step 1: Write capability registry tests**

Test `product.read`, `product.search`, and `order.read` independently. A disabled capability must return `CAPABILITY_DISABLED`; a scope-unavailable capability must return `CAPABILITY_UNAVAILABLE`; unknown providers must return a stable internal configuration error.

- [ ] **Step 2: Run tests and observe failure**

Run: `go test ./internal/provider -v`

Expected: FAIL because registry types are undefined.

- [ ] **Step 3: Define normalized models and narrow ports**

Define `Product`, `Variant`, `Order`, `OrderItem`, cursor page types, `ProductReader`, `ProductSearcher`, and `OrderReader`. Keep provider payloads out of public domain types except repository-only `json.RawMessage` fields.

- [ ] **Step 4: Implement registry resolution**

Registry lookup requires provider name, capability, enabled flag, and available flag before returning an adapter. It must not make network calls.

- [ ] **Step 5: Write repository integration tests**

Cover product/order upsert, variants/items replacement inside one transaction, tombstones, provider timestamp protection against stale updates, cursor pagination, case-insensitive title/SKU search, and tenant isolation.

- [ ] **Step 6: Implement repositories with explicit SQL**

Use pgx without an ORM. Cursor values encode `(sort_value, id)` as URL-safe base64 JSON and queries use stable keyset pagination. Do not use offset pagination.

- [ ] **Step 7: Verify and commit**

Run: `go test -race ./internal/commerce ./internal/provider && go test -race -tags=integration ./internal/store/postgres`

Expected: PASS.

```bash
git add internal/commerce internal/provider/registry* internal/store/postgres
git commit -m "feat: add commerce ports and tenant repositories"
```

## Task 5: Token encryption and redacted logging

**Files:**
- Create: `internal/secret/store.go`
- Create: `internal/secret/aesgcm.go`
- Create: `internal/secret/aesgcm_test.go`
- Create: `internal/observability/log.go`
- Create: `internal/observability/log_test.go`

- [ ] **Step 1: Write encryption tests**

Test round-trip encryption, random nonce uniqueness, wrong associated tenant/connection data rejection, tamper detection, unknown key version, and key rotation decrypting old ciphertext while encrypting new values with the current key.

- [ ] **Step 2: Verify failure**

Run: `go test ./internal/secret -v`

Expected: FAIL because the store does not exist.

- [ ] **Step 3: Implement AES-256-GCM envelope format**

Persist `version || nonce || ciphertext` as base64. Use `tenant_id + connection_id + provider` as authenticated additional data. Expose only `EncryptToken` and `DecryptToken`; do not expose raw KEKs.

- [ ] **Step 4: Add logging redaction tests and implementation**

Wrap `log/slog`. Redact keys matching `access_token`, `authorization`, `client_secret`, `email`, `phone`, and recursively redact those keys inside JSON payloads. Test that sentinel secrets never appear in output.

- [ ] **Step 5: Verify and commit**

Run: `go test -race ./internal/secret ./internal/observability`

Expected: PASS.

```bash
git add internal/secret internal/observability
git commit -m "feat: encrypt provider tokens and redact logs"
```

## Task 6: Shopify OAuth and connection lifecycle

**Files:**
- Create: `internal/provider/shopify/oauth.go`
- Create: `internal/provider/shopify/oauth_test.go`
- Create: `internal/connection/service.go`
- Create: `internal/connection/service_test.go`
- Create: `internal/store/postgres/oauth_state_repository.go`
- Create: `internal/httpapi/connections.go`
- Modify: `internal/httpapi/router.go`

- [ ] **Step 1: Write OAuth protocol tests**

Verify shop domains normalize only to `{shop}.myshopify.com`, authorization URLs include exact scopes and state, callback HMAC uses sorted query parameters and constant-time comparison, state is one-time and expires, and token exchange rejects non-2xx/malformed responses.

- [ ] **Step 2: Run tests and observe failure**

Run: `go test ./internal/provider/shopify ./internal/connection -v`

Expected: FAIL because OAuth components are undefined.

- [ ] **Step 3: Implement OAuth state persistence**

Add a migration for `oauth_states` containing hashed state, tenant, initiating user, shop domain, expiry, and consumed timestamp. Consume state atomically with `UPDATE ... WHERE consumed_at IS NULL AND expires_at > now() RETURNING ...`.

- [ ] **Step 4: Implement install and callback services**

Request only `read_products` and `read_orders` in phase one. On callback: verify state and HMAC, exchange token, encrypt it, fetch granted scopes, persist connection as `pending`, calculate capabilities, register required webhooks, enqueue initial product and order jobs, then transition to `active`. On a partial failure preserve `error` with a sanitized reason.

- [ ] **Step 5: Implement connection endpoints**

Add install redirect, callback, list, detail, capabilities, and disconnect endpoints. Install/disconnect require `tenant_admin`; callback is public but guarded by state and HMAC. Disconnect revokes local use immediately, removes encrypted token, marks the connection `revoked`, and creates a cleanup audit record.

- [ ] **Step 6: Verify with fake Shopify server**

Run: `go test -race ./internal/provider/shopify ./internal/connection ./internal/httpapi`

Expected: PASS; no test reaches the public internet.

- [ ] **Step 7: Commit**

```bash
git add internal/provider/shopify internal/connection internal/store internal/httpapi
git commit -m "feat: add Shopify OAuth connection lifecycle"
```

## Task 7: Shopify GraphQL client and catalog synchronization

**Files:**
- Create: `internal/provider/shopify/client.go`
- Create: `internal/provider/shopify/client_test.go`
- Create: `internal/provider/shopify/catalog.go`
- Create: `internal/provider/shopify/catalog_test.go`
- Create: `internal/catalog/service.go`
- Create: `internal/catalog/service_test.go`
- Create: `internal/testsupport/shopify.go`
- Create: `internal/testdata/shopify/products_page_1.json`
- Create: `internal/testdata/shopify/products_page_2.json`

- [ ] **Step 1: Write GraphQL client tests**

Assert endpoint construction uses the configured `2026-10` version, token header is present, HTTP and GraphQL errors map to stable provider errors, `Retry-After` and throttle cost are parsed, response bodies are size-limited, and request timeouts cancel work.

- [ ] **Step 2: Verify failure**

Run: `go test ./internal/provider/shopify -run 'TestClient|TestCatalog' -v`

Expected: FAIL because the client and catalog adapter are undefined.

- [ ] **Step 3: Implement the client**

Use injected `http.Client`, base URL, API version, and decrypted token. Never log headers or full payloads. Return structured throttle metadata so jobs can reschedule without sleeping inside a worker.

- [ ] **Step 4: Write catalog mapping and pagination tests**

Use checked-in fixtures covering products, variants, null optional fields, decimal prices, page cursors, deleted products, and a GraphQL user error. Assert normalized values and next cursor exactly.

- [ ] **Step 5: Implement catalog adapter and service**

The adapter supports page fetch and direct product fetch. The application service validates capability, enqueues refresh jobs, and reads list/detail/search from the repository; it never queries Shopify during normal GET requests.

- [ ] **Step 6: Verify and commit**

Run: `go test -race ./internal/provider/shopify ./internal/catalog`

Expected: PASS.

```bash
git add internal/provider/shopify internal/catalog internal/testsupport internal/testdata
git commit -m "feat: add Shopify catalog adapter"
```

## Task 8: Shopify order synchronization

**Files:**
- Create: `internal/provider/shopify/order.go`
- Create: `internal/provider/shopify/order_test.go`
- Create: `internal/order/service.go`
- Create: `internal/order/service_test.go`
- Create: `internal/testdata/shopify/orders_page.json`

- [ ] **Step 1: Write order mapping tests**

Fixtures must cover multiple currencies, discounts, tax, shipping, partially fulfilled orders, cancelled orders, multiple line items, absent product/variant references, and decimal precision.

- [ ] **Step 2: Verify failure**

Run: `go test ./internal/provider/shopify ./internal/order -run Order -v`

Expected: FAIL because order components are undefined.

- [ ] **Step 3: Implement order page and detail queries**

Use GraphQL cursor pagination and request only fields mapped into the normalized model or raw payload. Document Shopify's default historical order access limitation in the connection capability metadata; do not imply access to data outside granted scope.

- [ ] **Step 4: Implement order application service**

Normal list/detail reads use PostgreSQL. Refresh validates `order.read` and enqueues one idempotent job. Repository upsert replaces line items atomically and rejects stale provider timestamps.

- [ ] **Step 5: Verify and commit**

Run: `go test -race ./internal/provider/shopify ./internal/order`

Expected: PASS.

```bash
git add internal/provider/shopify internal/order internal/testdata
git commit -m "feat: add Shopify order adapter"
```

## Task 9: Webhook verification, inbox, and idempotent processing

**Files:**
- Create: `internal/provider/shopify/webhook.go`
- Create: `internal/provider/shopify/webhook_test.go`
- Create: `internal/webhook/service.go`
- Create: `internal/webhook/service_test.go`
- Create: `internal/store/postgres/webhook_repository.go`
- Create: `internal/httpapi/webhooks.go`
- Modify: `internal/httpapi/router.go`

- [ ] **Step 1: Write webhook HTTP tests**

Verify HMAC against exact raw bytes, enforce a request size limit, reject unknown shops and unsupported topics, accept duplicate deliveries without duplicate work, and return quickly after durable inbox insert. Include `app/uninstalled`, product create/update/delete, and order create/update/cancel topics.

- [ ] **Step 2: Run tests and observe failure**

Run: `go test ./internal/provider/shopify ./internal/webhook ./internal/httpapi -run Webhook -v`

Expected: FAIL because webhook components are undefined.

- [ ] **Step 3: Implement durable inbox insertion**

Calculate deduplication key from shop, topic, webhook ID header when present, and SHA-256 body hash. Insert inbox row and sync job in one DB transaction. A unique conflict returns success without a second job.

- [ ] **Step 4: Implement event processing**

Product/order events fetch canonical current data from Shopify before upsert when payload completeness is insufficient. Delete events tombstone records. `app/uninstalled` marks connection revoked and clears ciphertext. Processing updates attempts and sanitized error state.

- [ ] **Step 5: Verify and commit**

Run: `go test -race ./internal/provider/shopify ./internal/webhook ./internal/httpapi && go test -race -tags=integration ./internal/store/postgres -run Webhook`

Expected: PASS.

```bash
git add internal/provider/shopify internal/webhook internal/store/postgres internal/httpapi
git commit -m "feat: process Shopify webhooks idempotently"
```

## Task 10: PostgreSQL job queue, worker, retries, and reconciliation

**Files:**
- Create: `internal/syncjob/service.go`
- Create: `internal/syncjob/service_test.go`
- Create: `internal/syncjob/worker.go`
- Create: `internal/syncjob/worker_test.go`
- Create: `internal/store/postgres/sync_job_repository.go`
- Create: `internal/store/postgres/sync_job_repository_integration_test.go`
- Modify: `cmd/worker/main.go`
- Create: `internal/app/app.go`

- [ ] **Step 1: Write queue concurrency tests**

Start two claimers against the same DB and prove each job is claimed once using `FOR UPDATE SKIP LOCKED`. Verify expired leases are reclaimable, active leases are not, and tenant context is set before processing.

- [ ] **Step 2: Verify failure**

Run: `go test -tags=integration ./internal/store/postgres -run SyncJob -v`

Expected: FAIL because job repository is undefined.

- [ ] **Step 3: Implement lease-based job claiming**

Claim by priority and schedule time, set worker ID and lease expiry, and commit before executing external work. Heartbeat long jobs. Completion and failure updates must include the worker ID to prevent stale workers overwriting reclaimed jobs.

- [ ] **Step 4: Write retry policy tests**

Use an injected clock and deterministic random source. Assert exponential backoff with jitter, Shopify throttle retry time, maximum attempts, non-retryable auth failures, and transition to `degraded` after the configured consecutive failures.

- [ ] **Step 5: Implement dispatch and reconciliation**

Dispatch initial, incremental, refresh, and reconciliation jobs by resource type. Initial sync persists every successful page cursor. Reconciliation uses an overlap window before the last watermark so boundary updates are not lost; idempotent upserts absorb duplicates.

- [ ] **Step 6: Wire the worker process**

Start configured worker concurrency, stop claiming on cancellation, allow active jobs a bounded shutdown grace period, and release leases if shutdown ends before completion.

- [ ] **Step 7: Verify and commit**

Run: `go test -race ./internal/syncjob && go test -race -tags=integration ./internal/store/postgres -run SyncJob && go build ./cmd/worker`

Expected: PASS.

```bash
git add internal/syncjob internal/store/postgres internal/app cmd/worker
git commit -m "feat: add durable sync worker and reconciliation"
```

## Task 11: Product, order, connection, and job REST API

**Files:**
- Create: `internal/httpapi/products.go`
- Create: `internal/httpapi/products_test.go`
- Create: `internal/httpapi/orders.go`
- Create: `internal/httpapi/orders_test.go`
- Create: `internal/httpapi/jobs.go`
- Create: `internal/httpapi/jobs_test.go`
- Modify: `internal/httpapi/router.go`
- Create: `api/openapi.yaml`

- [ ] **Step 1: Write endpoint tests first**

Cover valid cursor pagination, invalid cursors, connection filters, title/SKU search, tombstone exclusion, not-found behavior, stale metadata, `202` refresh responses, duplicate refresh behavior, capability rejection, and cross-tenant access returning not found.

- [ ] **Step 2: Run tests and observe failure**

Run: `go test ./internal/httpapi -run 'Product|Order|Job|Connection' -v`

Expected: FAIL because handlers are incomplete.

- [ ] **Step 3: Implement handlers**

Parse and validate query parameters before service calls. Default and maximum page sizes are 50 and 250. Encode timestamps as RFC 3339 UTC and money as decimal strings with currency. Every response includes request ID; resource responses include `synced_at`, `source`, and `stale`.

- [ ] **Step 4: Write the complete OpenAPI contract**

Document authentication, all routes, schemas, cursor behavior, error codes, `202` jobs, stale semantics, and examples. Ensure no endpoint accepts a client-selected tenant ID.

- [ ] **Step 5: Validate contract and tests**

Run:

```bash
npx --yes @redocly/cli lint api/openapi.yaml
go test -race ./internal/httpapi
```

Expected: OpenAPI reports no errors and Go tests pass.

- [ ] **Step 6: Commit**

```bash
git add internal/httpapi api/openapi.yaml
git commit -m "feat: expose commerce query and refresh APIs"
```

## Task 12: Composition, containers, CI, E2E, and operational readiness

**Files:**
- Modify: `internal/app/app.go`
- Create: `internal/app/app_test.go`
- Modify: `cmd/api/main.go`
- Modify: `cmd/worker/main.go`
- Create: `Dockerfile`
- Modify: `deploy/docker-compose.yml`
- Create: `.github/workflows/ci.yml`
- Create: `tests/e2e/shopify_flow_test.go`
- Create: `docs/operations/runbook.md`
- Create: `README.md`

- [ ] **Step 1: Write composition smoke tests**

Build the application with fake Shopify, in-memory clock, test token store, and Testcontainers DB. Assert API health, worker startup, graceful shutdown, and no real network dependency.

- [ ] **Step 2: Wire the production composition root**

Construct config, logger, pgx pool, repositories, AES-GCM secret store, Shopify adapter factory, services, router, and worker. Apply DB migrations as an explicit command or deployment step, not concurrently from every replica.

- [ ] **Step 3: Add container and local stack**

Use a multi-stage Dockerfile pinned to the current Go 1.27 patch image and a distroless/non-root runtime. Compose starts PostgreSQL, API, and worker with health checks; secrets come from environment files excluded by `.gitignore`.

- [ ] **Step 4: Add CI**

CI runs formatting check, lint, race unit tests, integration tests with PostgreSQL, OpenAPI lint, vulnerability scan (`govulncheck`), and image build. Cache Go modules but never environment secrets.

- [ ] **Step 5: Add opt-in Shopify development-store E2E**

Gate with `SHOPIFY_E2E=1`. Test OAuth callback using a real development store setup documented in the runbook, initial product/order sync, webhook processing, manual refresh, and uninstall cleanup. Default CI skips this suite with an explicit message.

- [ ] **Step 6: Write the runbook**

Document migration order, required secrets, Shopify app URLs/scopes/webhooks, token key rotation, stuck job recovery, degraded connection diagnosis, replaying inbox rows safely, API version upgrade testing, backup/restore, and tenant deletion.

- [ ] **Step 7: Run the complete verification suite**

Run:

```bash
make fmt
make lint
go test -race ./...
go test -race -tags=integration ./...
npx --yes @redocly/cli lint api/openapi.yaml
go build ./cmd/api ./cmd/worker
docker compose -f deploy/docker-compose.yml config
```

Expected: every command succeeds; E2E is skipped unless explicitly enabled.

- [ ] **Step 8: Commit**

```bash
git add internal/app cmd Dockerfile deploy .github tests docs/operations README.md
git commit -m "chore: complete Shopify service deployment readiness"
```

## Final verification and release checkpoint

- [ ] Run `git status --short` and confirm no untracked or modified implementation files remain.
- [ ] Run `go test -race ./...` and integration tests from a clean checkout.
- [ ] Verify two tenant fixtures cannot read, refresh, process jobs for, or mutate each other's records.
- [ ] Verify logs contain no test token, email, phone, authorization header, or client secret sentinel.
- [ ] Verify Shopify network failure returns local product/order data with accurate `stale` metadata.
- [ ] Verify disabling each capability prevents provider calls and returns the documented error.
- [ ] Verify initial sync resumes from its last committed cursor after worker termination.
- [ ] Verify duplicate and out-of-order webhooks do not duplicate or regress data.
- [ ] Verify reconciliation repairs a deliberately omitted webhook update.
- [ ] Tag the first deployable release only after the Shopify development-store E2E passes.
