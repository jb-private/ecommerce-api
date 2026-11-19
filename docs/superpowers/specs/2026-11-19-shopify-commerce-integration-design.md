# Shopify Commerce Integration Design

## 1. 목적

멀티테넌트 이커머스 API의 첫 번째 provider로 Shopify를 연동한다. 1차 범위는 상품 조회, 상품 검색, 주문 조회이며, 이후 Amazon, Qoo10 Japan, TikTok Shop, Rakuten을 동일한 기능 계약에 연결할 수 있어야 한다.

시스템은 하이브리드 조회 방식을 사용한다. 일반 조회와 검색은 PostgreSQL에 동기화된 데이터를 사용하고, 사용자가 명시적으로 최신화를 요청할 때만 Shopify API 호출을 비동기 작업으로 실행한다. Webhook과 주기적 reconciliation으로 로컬 데이터를 최신 상태에 가깝게 유지한다.

## 2. 범위

### 포함

- 멀티테넌트 및 PostgreSQL RLS 기반 데이터 격리
- Shopify OAuth 앱 설치, 재설치, 연결 해제
- tenant별 provider connection과 capability 관리
- 상품 및 variant 초기·증분 동기화
- 주문 및 order item 초기·증분 동기화
- 상품 목록, 검색, 상세 조회
- 주문 목록 및 상세 조회
- 명시적 비동기 최신화
- Shopify webhook 검증, 저장, 중복 제거 및 처리
- reconciliation, 재시도 및 rate limit 대응
- 배포환경에 독립적인 queue, scheduler, secret storage 경계

### 제외

- 상품·재고·주문 변경
- 결제 거래, 수수료 및 정산 조회
- 배송상태와 배송추적
- 반품 및 환불 처리
- Shopify 외 provider 구현
- 특정 cloud provider에 종속된 인프라 구현

## 3. 주요 결정

| 항목 | 결정 |
|---|---|
| 서비스 형태 | 멀티테넌트 |
| Shopify 인증 | OAuth 앱 |
| 데이터 제공 | 로컬 우선 하이브리드 |
| 기본 DB | PostgreSQL |
| tenant 격리 | 공유 DB·공유 스키마, `tenant_id` 및 RLS |
| 모듈 경계 | 기능별 port와 플랫폼별 adapter |
| 최신화 요청 | 비동기 job, `202 Accepted` |
| 외부 장애 | 로컬 데이터와 최신성 metadata 반환 |
| 배포환경 | 미정, 인프라 port로 분리 |

## 4. 아키텍처

```text
Client
  -> REST API
    -> Application Service
      -> PostgreSQL
      -> Provider Registry
        -> Shopify Adapter
      -> Sync Queue
        -> Shopify Sync Worker

Shopify Webhook
  -> HMAC Verification
  -> Webhook Inbox
  -> Deduplication
  -> Sync Queue
  -> PostgreSQL
```

### 4.1 기능별 port

하나의 거대한 provider interface 대신 작은 기능별 interface를 사용한다.

```go
type ProductReader interface {
	GetProduct(ctx context.Context, req GetProductRequest) (Product, error)
}

type ProductSearcher interface {
	SearchProducts(ctx context.Context, req SearchProductsRequest) (ProductPage, error)
}

type OrderReader interface {
	GetOrder(ctx context.Context, req GetOrderRequest) (Order, error)
	ListOrders(ctx context.Context, req ListOrdersRequest) (OrderPage, error)
}
```

Provider registry는 connection에 활성화되고 실제 권한으로 사용할 수 있는 capability만 반환한다. 지원하지 않거나 비활성화된 기능은 provider 호출 전에 거부한다.

### 4.2 배포환경 독립 경계

다음 기능은 interface 뒤에 둔다.

- `SecretStore`: OAuth token 암호화·복호화와 key version 관리
- `EventQueue`: webhook 및 sync job 전달
- `Scheduler`: reconciliation 예약
- `Clock`: 시간 의존 로직 테스트

## 5. 데이터 모델

### 5.1 Tenant 및 연결

`tenants`

- `id`
- `name`
- `status`

`commerce_connections`

- `id`
- `tenant_id`
- `provider`
- `external_shop_id`
- `shop_domain`
- `status`: `pending`, `active`, `degraded`, `error`, `revoked`
- `granted_scopes`
- `access_token_ciphertext`
- `token_key_version`
- `installed_at`
- `disconnected_at`

`provider_capabilities`

- `tenant_id`
- `connection_id`
- `capability`
- `enabled`
- `available`
- `unavailable_reason`

1차 capability는 `product.read`, `product.search`, `order.read`이다.

### 5.2 상품

`products`

- `id`, `tenant_id`, `connection_id`, `external_id`
- `title`, `status`, `vendor`, `product_type`, `handle`
- `published_at`, `provider_updated_at`, `synced_at`
- `deleted_at`, `raw_payload`

`product_variants`

- `id`, `tenant_id`, `product_id`, `external_id`
- `sku`, `barcode`, `price`, `compare_at_price`
- `inventory_quantity`, `raw_payload`

### 5.3 주문

`orders`

- `id`, `tenant_id`, `connection_id`, `external_id`
- `order_number`, `status`, `financial_status`, `fulfillment_status`
- `currency`
- `subtotal`, `discount_total`, `tax_total`, `shipping_total`, `total`
- `ordered_at`, `provider_updated_at`, `synced_at`
- `deleted_at`, `raw_payload`

`order_items`

- `id`, `tenant_id`, `order_id`, `external_id`
- `product_external_id`, `variant_external_id`
- `sku`, `title`, `quantity`, `unit_price`, `total_price`

금액은 `NUMERIC`으로 저장하고 ISO 4217 통화 코드를 함께 보존한다. 외부 ID는 문자열로 저장한다. provider resource의 기본 고유키는 `(tenant_id, connection_id, external_id)`이다.

### 5.4 동기화

`webhook_inbox`

- `id`, `tenant_id`, `connection_id`, `provider`, `topic`
- `deduplication_key`, `payload`
- `received_at`, `processed_at`, `processing_status`
- `attempts`, `last_error`

`sync_jobs`

- `id`, `tenant_id`, `connection_id`, `resource_type`
- `sync_type`: `initial`, `incremental`, `refresh`, `reconciliation`
- `cursor`, `watermark`, `status`, `attempts`
- `scheduled_at`, `started_at`, `completed_at`, `last_error`

Shopify webhook에 안정적인 event ID가 없는 경우 topic, shop, resource identifier 및 payload 특성으로 deduplication key를 계산한다. DB upsert와 provider update timestamp 검사는 최종 멱등성 방어선이다.

## 6. 외부 REST API

```http
GET    /v1/oauth/shopify/install
GET    /v1/oauth/shopify/callback
GET    /v1/connections
GET    /v1/connections/{connection_id}
DELETE /v1/connections/{connection_id}
GET    /v1/connections/{connection_id}/capabilities

GET  /v1/products
GET  /v1/products/{product_id}
POST /v1/products/{product_id}/refresh

GET  /v1/orders
GET  /v1/orders/{order_id}
POST /v1/orders/{order_id}/refresh

POST /v1/webhooks/shopify
GET  /v1/sync-jobs/{job_id}
POST /v1/connections/{connection_id}/sync
```

목록 API는 cursor pagination을 사용한다. tenant는 인증된 사용자 context에서 결정하며 요청 body나 query의 임의 `tenant_id`를 신뢰하지 않는다.

최신화 endpoint는 `202 Accepted`와 `sync_job_id`를 반환한다. 동일 resource에 활성 refresh job이 있으면 기존 job을 반환하거나 `SYNC_ALREADY_RUNNING`으로 응답하는 일관된 정책을 적용한다.

응답에는 데이터 최신성을 포함한다.

```json
{
  "data": {},
  "meta": {
    "synced_at": "2026-11-19T00:00:00Z",
    "source": "local",
    "stale": false
  }
}
```

`stale` 판단 기준은 resource와 sync 정책별 설정값으로 관리한다.

## 7. OAuth 및 연결 수명주기

1. 인증된 tenant 관리자가 설치를 요청한다.
2. 서버가 단기 만료 state와 nonce를 생성해 저장한다.
3. 사용자를 Shopify 권한 승인 화면으로 이동한다.
4. callback에서 state, HMAC, shop domain을 검증한다.
5. authorization code를 access token으로 교환한다.
6. token을 암호화해 저장하고 실제 scope를 기록한다.
7. capability를 평가하고 필수 webhook을 등록한다.
8. 초기 sync job을 생성한다.
9. 모든 필수 단계가 성공하면 connection을 `active`로 전환한다.

필수 scope 또는 webhook 등록이 실패하면 연결을 `active`로 만들지 않는다. 앱 제거 webhook을 받으면 connection을 `revoked`로 전환하고 token을 폐기하며 개인정보 정리 job을 생성한다.

## 8. 동기화

### 8.1 초기 동기화

- Shopify GraphQL Admin API cursor pagination을 사용한다.
- 작은 batch로 upsert한다.
- 성공한 cursor를 저장하고 worker 재시작 시 재개한다.
- Shopify에서 허용한 주문 기간과 scope만 동기화한다.

### 8.2 증분 동기화

- 상품·주문 webhook을 우선 처리한다.
- webhook은 검증·저장·enqueue 후 빠르게 응답한다.
- 중복 전달을 허용하고 처리는 멱등하게 만든다.
- 현재 `provider_updated_at`보다 오래된 이벤트가 데이터를 되돌리지 못하게 한다.
- 삭제는 tombstone으로 처리한다.

### 8.3 Reconciliation

- connection별 watermark 이후 변경 데이터를 주기적으로 조회한다.
- webhook 유실과 처리 실패로 생긴 불일치를 복구한다.
- 장기 실패 connection은 `degraded`로 전환한다.

### 8.4 Rate limit과 재시도

- Shopify adapter가 GraphQL throttle 정보를 해석한다.
- 재시도 가능한 오류는 exponential backoff와 jitter로 재예약한다.
- 인증·권한 오류는 자동 반복하지 않고 connection 상태를 갱신한다.
- job은 최대 시도 횟수 후 실패 상태와 원인을 보존한다.

## 9. 오류 계약

```json
{
  "error": {
    "code": "PROVIDER_RATE_LIMITED",
    "message": "외부 플랫폼 요청이 제한되었습니다.",
    "retryable": true,
    "request_id": "req_..."
  }
}
```

공통 오류 코드는 다음과 같다.

- `INVALID_REQUEST`
- `UNAUTHORIZED`
- `FORBIDDEN`
- `CONNECTION_NOT_FOUND`
- `CAPABILITY_DISABLED`
- `CAPABILITY_UNAVAILABLE`
- `RESOURCE_NOT_FOUND`
- `PROVIDER_UNAUTHORIZED`
- `PROVIDER_RATE_LIMITED`
- `PROVIDER_UNAVAILABLE`
- `SYNC_ALREADY_RUNNING`
- `SYNC_FAILED`
- `INTERNAL_ERROR`

외부 오류 원문은 민감정보를 제거한 후 내부 log와 job 진단 정보에만 남긴다.

## 10. 보안

- access token은 envelope encryption과 key versioning을 적용한다.
- token과 개인정보를 log, trace, API 오류에서 제거한다.
- webhook HMAC는 raw request body로 검증한다.
- OAuth callback의 shop domain과 state를 검증한다.
- tenant 소유 테이블에 `tenant_id`, 복합 index, RLS를 적용한다.
- API와 worker 모두 DB session에 tenant context를 설정한다.
- raw payload에는 보존기간과 개인정보 삭제 정책을 적용한다.
- 설치, 연결 해제, capability 변경, 수동 sync에 audit log를 남긴다.

## 11. 테스트

- 단위 테스트: 변환, capability, HMAC, pagination, 오류 mapping
- contract 테스트: Shopify GraphQL 및 webhook fixture
- PostgreSQL 통합 테스트: migration, upsert, unique constraint, RLS
- worker 테스트: 중복·역순 event, 재시도, cursor 재개, throttle
- E2E 테스트: development store OAuth부터 연결 해제까지
- 장애 테스트: Shopify timeout, DB·worker 재시작, queue 재전달

## 12. 운영 및 관측성

최소한 다음 metric과 구조화 log를 제공한다.

- provider와 connection별 API 성공률 및 latency
- GraphQL throttle 상태와 rate-limit 재시도 횟수
- webhook 수신량, 처리 지연, 실패 및 중복량
- sync job 대기·실행·실패 시간
- connection별 마지막 성공 sync 시각
- reconciliation에서 발견된 불일치 건수

모든 log에는 `request_id`, `tenant_id`, `connection_id`, `job_id` 중 해당 identifier를 포함하되 개인정보와 token은 포함하지 않는다.

## 13. 완료 기준

- 두 개 이상의 tenant 사이에서 API와 worker 경로 모두 데이터 격리가 검증된다.
- Shopify OAuth 설치, 재설치, 연결 해제가 성공한다.
- 상품 조회·검색 및 주문 조회가 로컬 DB에서 제공된다.
- 초기 sync가 중단 지점부터 재개된다.
- webhook 중복과 역순 수신으로 중복 또는 데이터 회귀가 발생하지 않는다.
- reconciliation이 webhook 누락을 복구한다.
- 외부 장애 시 마지막 동기화 데이터와 최신성 정보를 반환한다.
- capability 비활성화 시 provider 호출이 발생하지 않는다.
- token과 개인정보가 log에 노출되지 않는다.
- Shopify API 버전이 설정에 명시되고 upgrade contract test가 가능하다.

## 14. 후속 단계

이 설계 승인 후 별도 구현계획에서 package 구조, migration 순서, endpoint별 테스트, OAuth flow, Shopify adapter, worker 및 운영 기능을 작은 작업 단위로 나눈다. 결제·정산과 배송은 1차 범위 완료 후 각각 독립된 설계로 진행한다.
