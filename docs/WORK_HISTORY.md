# 작업 이력

마지막 확인일: 2026-11-23

이 문서는 구현계획 대비 실제 코드 상태를 기록합니다. 계획에 존재한다는 이유만으로 구현 완료로 판단하지 않으며, 코드·테스트·커밋이 확인된 항목만 완료로 표시합니다.

## 현재 진행점

전체 구현계획 12개 Task 중 다음 상태입니다.

| Task | 내용 | 상태 | 근거 |
|---:|---|---|---|
| 1 | Go module, API/worker 기반, quality gate | 완료 | `94a3403` |
| 2 | 안정적 오류, JWT 인증, HTTP 기반 | 완료 | `6caf391` |
| 3 | PostgreSQL schema, RLS, tenant transaction | 완료 | `61c0bd5` |
| 4 | Commerce domain, capability registry, repository | 부분 완료 | `8f0a695`; repository 미구현 |
| 5 | Token 암호화와 log redaction | 미착수 | 관련 package 없음 |
| 6 | Shopify OAuth와 connection lifecycle | 미착수 | 관련 package 없음 |
| 7 | Shopify GraphQL client와 catalog sync | 미착수 | 관련 package 없음 |
| 8 | Shopify order sync | 미착수 | 관련 package 없음 |
| 9 | Webhook inbox와 멱등 처리 | 미착수 | schema만 존재 |
| 10 | Job queue, worker, reconciliation | 미착수 | schema와 process skeleton만 존재 |
| 11 | Product/order/connection/job REST API | 미착수 | 계약 문서만 존재 |
| 12 | Composition, container, CI, E2E, 운영 준비 | 미착수 | PostgreSQL Compose만 존재 |

## 구현된 내용

### 프로젝트 기반

- Go 1.27 module과 API/worker command
- signal 기반 graceful process lifecycle
- lint, race test, build Make target
- 엄격한 환경변수 검증과 Shopify API version `2026-10` 고정

### 인증과 HTTP

- HS256 JWT 검증
- issuer, audience, expiration, subject, `tenant_id` 검증
- `alg=none` 및 잘못된 algorithm 거부
- tenant principal의 context 전달
- role middleware
- request ID 생성·전달
- 안정적인 JSON 오류 형식과 내부 cause 비노출
- `GET /health/live`

### 데이터베이스

- tenant, provider connection, capability
- product, variant, order, order item
- webhook inbox, sync job, audit log
- 금액용 `NUMERIC(20,4)`, payload용 `JSONB`
- active sync job 중복 방지 partial index
- 모든 tenant table의 강제 RLS
- transaction-local `app.tenant_id` 설정
- zero tenant ID와 tenant context 누락 차단

### Commerce 추상화

- Product, Variant, Order, OrderItem 공통 model
- `ProductReader`, `ProductSearcher`, `OrderReader` port
- `product.read`, `product.search`, `order.read` capability
- disabled/unavailable/unknown provider 검사 registry

## 검증 이력

2026-11-23 `main` 병합 전후 다음 검증을 통과했습니다.

```bash
make lint
make test
make build
go test -race -count=1 -tags=integration ./internal/store/postgres
```

- lint: 0 issues
- race 단위 테스트: 통과
- API/worker build: 통과
- PostgreSQL 16 Testcontainers migration: 통과
- tenant A가 tenant B의 product를 조회·수정하지 못함을 확인
- tenant context 없는 runtime query 실패 확인

## 아직 사용할 수 없는 기능

- Shopify 설치·OAuth callback
- Shopify access token 저장 및 rotation
- Shopify 상품·주문 동기화
- 상품·주문 목록·검색·상세 REST API
- refresh job
- webhook 수신 및 HMAC 검증
- worker의 job claim·retry·reconciliation
- OpenAPI의 `planned` operation 전체

API server를 실행해도 현재 실사용 가능한 endpoint는 `GET /health/live`뿐입니다.

## 다음 작업

Task 4의 남은 범위를 먼저 완료합니다.

1. `connection_repository.go`
2. `catalog_repository.go`
3. `order_repository.go`
4. product/order upsert와 timestamp 역행 방지
5. variant/order item 원자적 교체
6. title·SKU 검색
7. offset 없는 keyset cursor pagination
8. 실제 PostgreSQL repository 통합 테스트

이후 Task 5 token 암호화와 log redaction으로 진행합니다.

## 커밋 이력

| 커밋 | 내용 |
|---|---|
| `9c2f336` | Shopify 연동 설계 문서 |
| `cb99640` | 12단계 구현계획 |
| `c24a580` | local worktree ignore 설정 |
| `94a3403` | Go API/worker 초기화 |
| `6caf391` | JWT 인증과 API 오류 기반 |
| `61c0bd5` | PostgreSQL schema와 tenant RLS |
| `8f0a695` | Commerce port와 capability registry |

## 문서 갱신 규칙

- 기능 구현 커밋마다 Task 상태와 근거 커밋을 갱신합니다.
- 일부만 완료했다면 `완료`가 아니라 `부분 완료`로 표시합니다.
- 검증 명령을 실제로 실행한 경우에만 검증 이력에 추가합니다.
- API endpoint가 구현되면 `api/openapi.yaml`의 `x-implementation-status`를 `implemented`로 변경합니다.
