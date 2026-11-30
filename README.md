# Ecommerce API

여러 판매 채널을 동일한 계약으로 연결하기 위한 멀티테넌트 Go 백엔드입니다. 첫 번째 provider는 Shopify이며, 로컬 PostgreSQL 조회 모델과 외부 API를 조합하는 하이브리드 동기화 구조를 목표로 합니다.

> Shopify 설치 및 콜백은 암호화된 자격증명 저장까지 처리합니다. 연결은 `pending` 상태로 유지되며 상품·주문 동기화 및 조회는 후속 단계입니다. API 시작에는 PostgreSQL 연결이 필요합니다.

## 현재 구현 상태

| 영역 | 상태 |
|---|---|
| Go API/worker 실행 기반 | 완료 |
| 환경변수 검증 | 완료 |
| JWT 검증 및 tenant principal | 완료 |
| 공통 JSON 오류 계약 | 완료 |
| PostgreSQL 핵심 스키마 | 완료 |
| PostgreSQL RLS tenant 격리 | 완료 |
| Commerce model·기능별 port | 완료 |
| Capability registry | 완료 |
| Product/order repository | 미구현 |
| Shopify OAuth·GraphQL adapter | OAuth 자격증명 저장까지 구현. GraphQL 어댑터 미구현 |
| Webhook·sync worker·reconciliation | 미구현 |
| 상품·주문 REST API | 미구현 |

상세 진행 내역은 [작업 이력](docs/WORK_HISTORY.md), 목표 구조는 [설계 문서](docs/superpowers/specs/2026-11-19-shopify-commerce-integration-design.md), 후속 작업은 [구현계획](docs/superpowers/plans/2026-11-19-shopify-commerce-integration.md)을 참조합니다.

## 아키텍처 방향

```text
Client
  -> REST API
    -> Application Service
      -> PostgreSQL (기본 조회)
      -> Provider Registry
        -> Shopify Adapter (명시적 최신화)
      -> Sync Queue / Worker

Shopify Webhook
  -> HMAC 검증
  -> Webhook Inbox
  -> 비동기 처리
  -> PostgreSQL
```

- 모든 tenant 소유 데이터는 `tenant_id`와 PostgreSQL RLS로 격리합니다.
- 일반 조회는 로컬 DB를 사용하고 명시적 refresh는 비동기 job으로 처리합니다.
- Shopify 외 플랫폼은 기능별 port를 구현해 추가합니다.
- provider capability는 tenant 연결별로 활성화·사용 가능 여부를 구분합니다.

## 요구사항

- Go 1.27+
- PostgreSQL 16+
- Docker 및 Docker Compose(로컬 DB와 통합 테스트)

## 로컬 준비

```bash
docker compose -f deploy/docker-compose.yml up -d postgres
go mod download
```

현재 migration은 자동 실행되지 않습니다. Goose를 사용해 별도로 적용합니다.

```bash
go tool goose -dir internal/store/migrations postgres "$DATABASE_URL" up
```

## 환경변수

| 이름 | 필수 | 설명 |
|---|---:|---|
| `APP_ENV` | 아니요 | `development`, `test`, `production`; 기본 `development` |
| `HTTP_ADDR` | 아니요 | API listen 주소; 기본 `:8080` |
| `DATABASE_URL` | 예 | PostgreSQL 연결 문자열 |
| `PUBLIC_BASE_URL` | 예 | 외부 callback 기준 URL; development 외에는 HTTPS 필수 |
| `JWT_HS256_SECRET` | 예 | 최소 32바이트 JWT 검증 secret |
| `JWT_ISSUER` | 예 | 허용 JWT issuer |
| `JWT_AUDIENCE` | 예 | 허용 JWT audience |
| `TOKEN_KEK_BASE64` | 예 | 32바이트 token KEK의 Base64 값 |
| `SHOPIFY_CLIENT_ID` | 예 | Shopify app client ID |
| `SHOPIFY_CLIENT_SECRET` | 예 | Shopify app client secret |
| `WORKER_CONCURRENCY` | 아니요 | worker 동시 처리 수; 기본 `4` |
| `JOB_POLL_INTERVAL` | 아니요 | job poll 주기; 기본 `1s` |
| `PRODUCT_STALE_AFTER` | 아니요 | 상품 stale 기준; 기본 `15m` |
| `ORDER_STALE_AFTER` | 아니요 | 주문 stale 기준; 기본 `5m` |

## 실행

```bash
go run ./cmd/api
go run ./cmd/worker
```

API liveness 확인:

```bash
curl http://localhost:8080/health/live
```

```json
{"status":"ok"}
```

현재 worker는 process lifecycle만 구현되어 있으며 sync job을 처리하지 않습니다.

## 개발 명령

```bash
make fmt
make lint
make test
make build
```

PostgreSQL RLS 통합 테스트:

```bash
go test -race -count=1 -tags=integration ./internal/store/postgres
```

## API 문서

- 내부 사용 가이드: [docs/API.md](docs/API.md)
- OpenAPI 3.1 계약: [api/openapi.yaml](api/openapi.yaml)

OpenAPI의 각 operation에는 다음 구현 상태가 표시됩니다.

- `implemented`: 현재 코드에서 호출 가능
- `planned`: 계약은 정의됐지만 구현되지 않음

미구현 endpoint를 실제 서비스에서 호출 가능한 것으로 간주하면 안 됩니다.

## 보안 원칙

- tenant는 요청 parameter가 아니라 검증된 JWT의 `tenant_id` claim에서 결정합니다.
- HS256 외 JWT algorithm은 거부합니다.
- 외부 provider token은 평문 저장·로그 출력을 금지합니다.
- tenant DB 접근은 반드시 tenant transaction과 RLS를 통과해야 합니다.
- provider 내부 오류와 secret은 공개 오류 응답에 포함하지 않습니다.

## 라이선스

Private repository. 외부 배포 및 사용 조건은 저장소 소유자 정책을 따릅니다.
