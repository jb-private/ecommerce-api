# 내부 API 사용 가이드

기준 OpenAPI 문서: [`api/openapi.yaml`](../api/openapi.yaml)

## 구현 상태 확인

각 operation의 `x-implementation-status`를 먼저 확인합니다.

- `implemented`: 현재 호출 가능
- `planned`: 계약 검토용이며 아직 호출 불가

현재 liveness와 Shopify OAuth 설치·콜백을 제공합니다. 설치 요청은 tenant 관리자 JWT로 인증하며, 동일 브라우저가 HTTPS 콜백에서 설치 쿠키를 반환해야 합니다. 콜백은 자격증명을 저장하면 `204 No Content`를 반환합니다. 연결은 `pending` 상태로 유지됩니다.

## Base URL

환경별 base URL은 배포 설정의 `PUBLIC_BASE_URL`을 따릅니다. 로컬 기본 예시는 다음과 같습니다.

```text
http://localhost:8080
```

## 인증

보호된 API는 bearer JWT를 사용합니다.

```http
Authorization: Bearer <JWT>
```

필수 claim:

```json
{
  "sub": "user-id",
  "tenant_id": "11111111-1111-4111-8111-111111111111",
  "roles": ["tenant_admin"],
  "iss": "configured-issuer",
  "aud": ["configured-audience"],
  "exp": 1790000000
}
```

- tenant는 JWT의 `tenant_id`로만 결정합니다.
- query나 body로 tenant를 선택할 수 없습니다.
- 관리 작업에는 `tenant_admin` role이 필요합니다.
- HS256 이외 algorithm은 허용하지 않습니다.

## Request ID

요청에 `X-Request-ID`를 전달할 수 있습니다. 없으면 서버가 생성하며 응답 header와 오류 body에 반환합니다.

## 오류 형식

```json
{
  "error": {
    "code": "CAPABILITY_DISABLED",
    "message": "product.read 기능이 비활성화되었습니다.",
    "retryable": false,
    "request_id": "req_123"
  }
}
```

주요 오류 코드:

| 코드 | 의미 |
|---|---|
| `INVALID_REQUEST` | parameter 또는 body가 유효하지 않음 |
| `UNAUTHORIZED` | JWT가 없거나 유효하지 않음 |
| `FORBIDDEN` | 필요한 role이 없음 |
| `CONNECTION_NOT_FOUND` | 현재 tenant의 연결을 찾을 수 없음 |
| `CAPABILITY_DISABLED` | tenant 설정에서 기능이 꺼짐 |
| `CAPABILITY_UNAVAILABLE` | provider scope·지역 등의 이유로 사용할 수 없음 |
| `RESOURCE_NOT_FOUND` | 현재 tenant의 resource를 찾을 수 없음 |
| `PROVIDER_UNAUTHORIZED` | provider 인증 만료·철회 |
| `PROVIDER_RATE_LIMITED` | provider 호출 제한 |
| `PROVIDER_UNAVAILABLE` | provider 장애·timeout |
| `SYNC_ALREADY_RUNNING` | 동일한 sync 작업이 이미 실행 중 |
| `SYNC_FAILED` | sync 작업 실패 |
| `INTERNAL_ERROR` | 외부에 상세 원인을 노출하지 않는 내부 오류 |

## Pagination

목록 API는 opaque cursor를 사용합니다.

```http
GET /v1/products?connection_id=<uuid>&limit=50&cursor=<opaque-cursor>
```

- 기본 `limit`: 50
- 최대 `limit`: 250
- cursor 내부 구조에 의존하지 않습니다.
- 다음 페이지는 응답 `meta.next_cursor`를 그대로 전달합니다.

## 데이터 최신성

상품·주문 응답은 다음 metadata를 포함하도록 계획되어 있습니다.

```json
{
  "data": {},
  "meta": {
    "synced_at": "2026-11-23T12:00:00Z",
    "source": "local",
    "stale": false
  }
}
```

일반 GET은 PostgreSQL 데이터를 반환합니다. 명시적 refresh는 `202 Accepted`와 `sync_job_id`를 반환하는 비동기 작업입니다.

## 현재 호출 예시

```bash
curl -i http://localhost:8080/health/live
```

```http
HTTP/1.1 200 OK
Content-Type: application/json
X-Request-ID: ...

{"status":"ok"}
```

## 계약 변경 규칙

- 하위 호환 추가는 minor 변경으로 취급합니다.
- field 제거·형식 변경은 별도 version endpoint 또는 migration 기간이 필요합니다.
- 구현 전 operation은 반드시 `planned`로 유지합니다.
- handler 구현과 contract test가 병합될 때만 `implemented`로 전환합니다.
