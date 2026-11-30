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
| 4 | Commerce domain, capability registry, repository | 구현 | `71b6d36`, `8e1dcd5` |
| 5 | Token 암호화와 log redaction | 기반 구현 | AES-256-GCM 키 교체 및 구조화 로그 마스킹 사용 가능. OAuth 저장 및 런타임 연결은 후속 작업 |
| 6 | Shopify OAuth와 connection lifecycle | 부분 완료 | 자격증명 저장, 연결 조회·기능 조회·로컬 해제 구현. 활성화·토큰 갱신·실스토어 검증 필요 |
| 7 | Shopify GraphQL client와 catalog sync | 부분 완료 | 상품·variant 페이지 조회 및 공통 모델 변환 구현. worker 저장 및 실제 스토어 검증 필요 |
| 8 | Shopify order sync | 부분 완료 | 주문·line item 페이지 조회 및 금액 변환 구현. worker 저장 및 실제 스토어 검증 필요 |
| 9 | Webhook inbox와 멱등 처리 | 부분 완료 | HMAC 검증 및 중복 방지 inbox 저장 구현. worker 이벤트 처리 및 DB 통합 검증 필요 |
| 10 | Job queue, worker, reconciliation | 부분 완료 | OAuth 설치 시 초기 작업 생성. worker가 lease, 페이지 진행 및 제한된 재시도를 처리. inbox 처리, 주기 실행 및 DB 통합 검증 필요 |
| 11 | Product/order/connection/job REST API | 부분 완료 | 연결 API와 상품·주문 로컬 목록·상세 구현. 갱신·작업 API는 미구현 |
| 12 | Composition, container, CI, E2E, 운영 준비 | 부분 완료 | Dockerfile 및 CI 추가. Docker 빌드·개발 스토어 E2E 검증 필요 |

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

- Shopify 연결 활성화·해제 및 만료 토큰 갱신
- Shopify access token 저장 및 rotation
- Shopify 상품·주문 동기화
- 상품·주문 목록·검색·상세 REST API
- refresh job
- webhook 수신 및 HMAC 검증
- worker의 job claim·retry·reconciliation
- OpenAPI의 `planned` operation 전체

Shopify 설치·콜백은 구현했으며 실제 개발 스토어에서의 검증이 남아 있습니다.

## 다음 작업

Task 6에서 Shopify OAuth 및 연결 수명주기를 구현하고 토큰 저장에 암호화 모듈을 연결합니다. 키 교체 시 현재 키로 새 토큰을 암호화하며 기존 데이터의 복호화에 필요한 이전 키는 키링에 유지합니다. 로그 마스킹은 구조화 필드에 적용되므로 메시지 문자열에 토큰이나 개인정보를 직접 넣지 않습니다.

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
