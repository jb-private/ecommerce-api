# Ecommerce API 운영 가이드

## 배포 전 검증

로컬에서 `make lint test build`를 실행합니다. Docker 실행 환경에서 `go test -race -count=1 -tags=integration ./internal/store/postgres`와 `docker build -t ecommerce-api:local .`를 실행합니다.

## 데이터베이스와 API

별도 마이그레이션 작업에서 Goose로 `internal/store/migrations`를 적용합니다. API에는 `ecommerce_app` 역할을 상속하고 테이블 소유권과 `BYPASSRLS` 권한이 없는 런타임 계정을 설정합니다. 앱 프로세스의 `DATABASE_URL`에는 런타임 계정을 사용합니다.

배포 설정에 JWT 발급자와 대상, JWT 검증 키, 토큰 암호화 키, Shopify 앱 자격증명을 주입합니다. 키와 토큰을 이미지나 로그에 포함하지 않습니다. 배포 이후 `GET /health/live`로 프로세스 응답을 확인합니다.

## Shopify 개발 스토어

1. 앱의 허용 콜백에 `PUBLIC_BASE_URL`의 `/v1/oauth/shopify/callback` HTTPS URL을 등록합니다.
2. 테넌트 관리자 JWT로 설치를 시작하고, 동일 브라우저에서 Shopify 권한 승인을 마칩니다.
3. 콜백 응답이 `204`인지 확인하고 연결 목록에서 `pending` 연결을 확인합니다.
4. 다른 테스트 테넌트에서 해당 연결이 조회되지 않는지 확인합니다.
5. 로컬 연결 해제 후 상태가 `revoked`인지 확인합니다.

자동 토큰 갱신, 동기화 worker, webhook 수신 및 누락 복구가 연결된 뒤 해당 흐름을 배포 검증에 추가해야 합니다. 현재 worker 실행 파일은 서비스 처리에 사용할 수 없습니다.
