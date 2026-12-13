# blog-be

인포팀 블로그(`blog.gistory.me`)의 글 상세 페이지 **이모지 반응** API. Go + Postgres, 로그인 없음(익명).
댓글은 범위 밖이지만 `internal/httpapi`에 `register*` 함수 단위로 라우트를 추가하는 구조라 같은 서버에 붙일 수 있다.

## 실행

```bash
cp .env.example .env            # 필요하면 수정
docker compose up -d db         # 로컬 Postgres (localhost:5432)
set -a; source .env; set +a
go run ./cmd/server             # AUTO_MIGRATE=true면 시작 시 마이그레이션 적용
```

컨테이너로 한 번에: `docker compose --profile app up --build` (API는 `:8080`).

```bash
go test ./...                   # 단위 테스트 (DB 불필요)
TEST_DATABASE_URL='postgres://blog:blog@localhost:5432/blog?sslmode=disable' go test ./internal/store/   # DB 통합 테스트
```

`TEST_DATABASE_URL`이 없으면 통합 테스트는 skip된다(testcontainers 대신 compose의 Postgres를 재사용). 테스트는 `ffff…01` 한 글 id의 행만 만들고 지운다.

## API

`pageId`는 Notion page id: 32자 hex 또는 하이픈 포함 UUID(대소문자 무관). 두 표기는 같은 글로 취급(소문자·하이픈 제거로 정규화). 형식이 틀리면 `400`.

반응 타입은 `like`, `love`, `fire`, `clap` 고정.

### `GET /articles/{pageId}/reactions`

```json
{"like":3,"love":1,"fire":0,"clap":2}
```

모든 타입 키를 항상 포함한다. `Cache-Control: public, s-maxage=30, stale-while-revalidate=60`.

### `POST /articles/{pageId}/reactions`

요청: `{"type":"like","delta":1}` (`delta`는 `1` 또는 `-1`). 응답: 갱신된 전체 카운트(GET과 같은 형태, `Cache-Control: no-store`).
카운트는 0 아래로 내려가지 않는다(`GREATEST(count + delta, 0)`, 단일 쿼리라 원자적).

| 상태 | 원인 |
| --- | --- |
| 400 | 잘못된 `pageId` / `type` / `delta`, 깨진 JSON, 알 수 없는 필드, 1KB 초과 본문 |
| 429 | IP당 분당 한도 초과 (`Retry-After` 헤더 포함) |
| 500 | 저장소 오류 |

에러 본문: `{"error":"..."}`.

### `GET /articles/{pageId}/views`

`{"views":12}`. 한 번도 조회되지 않은 글은 `0`. `Cache-Control: public, s-maxage=30, stale-while-revalidate=60`.

### `POST /articles/{pageId}/views`

본문 없음. 조회수를 1 올리고 `{"views":13}`을 반환(`no-store`). 같은 세션의 중복 집계 방지는 클라이언트(FE) 몫이며, 서버는 IP당 분당 한도만 적용한다. 잘못된 `pageId`는 `400`.

### `GET /healthz`

`{"status":"ok"}` (프로세스 생존 확인, DB는 조회하지 않음).

## 환경변수

| 이름 | 기본값 | 설명 |
| --- | --- | --- |
| `DATABASE_URL` | (필수) | Postgres 접속 문자열 |
| `PORT` | `8080` | 리슨 포트 |
| `CORS_ALLOWED_ORIGINS` | `https://blog.gistory.me` | 쉼표 구분 허용 origin(정확 일치). 로컬 개발은 `http://localhost:3000` 추가 |
| `RATE_LIMIT_PER_MINUTE` | `30` | IP당 POST 분당 한도. `0`이면 끔 |
| `TRUST_PROXY_HEADERS` | `true` | `true`면 `X-Forwarded-For`의 첫 값을 클라이언트 IP로 사용 |
| `TRUSTED_PROXY_CIDRS` | (빈 값) | 지정하면 직접 연결한 peer가 이 CIDR/IP에 속할 때만 `X-Forwarded-For`를 신뢰 |
| `AUTO_MIGRATE` | `true` | 시작 시 임베드된 마이그레이션 적용 |

## 동작 메모

- **Rate limit**: 프로세스 메모리 기반 고정 윈도우(분 단위)이고 POST에만 적용한다. 검증 실패한 요청도 횟수에 포함된다. 레플리카가 N개면 실질 한도는 최대 N배.
- **X-Forwarded-For**: 첫 값은 클라이언트가 위조할 수 있다. 프록시가 헤더를 덮어쓰거나(append가 아닌) 앞단이 신뢰할 수 있을 때만 `TRUST_PROXY_HEADERS=true`를 쓰고, 가능하면 `TRUSTED_PROXY_CIDRS`로 프록시 대역을 제한할 것.
- **CORS**: 허용되지 않은 origin에는 CORS 헤더를 붙이지 않고, 그 origin의 preflight는 403. `Vary: Origin` 설정.
- **캐시**: GET은 CDN 캐시 30초라 POST 직후의 GET은 잠시 이전 값을 줄 수 있다. 프론트는 POST 응답으로 낙관적 갱신을 하면 된다.
- 이 서비스는 같은 사람이 같은 반응을 여러 번 누르는 것을 막지 않는다(익명 + IP rate limit만).

## 구조

```
cmd/server            main (설정 → pgx 풀 → 마이그레이션 → HTTP 서버, graceful shutdown)
internal/config       환경변수 로딩/검증
internal/reaction     도메인 규칙(타입, delta, pageId 정규화)
internal/httpapi      라우터, CORS, rate limit, 클라이언트 IP, 핸들러 (ReactionStore 인터페이스 사용)
internal/store        pgx Postgres 구현 + migrations/*.sql (embed)
```

스키마: `article_reactions(article_id text, type text, count bigint, primary key(article_id, type))`, `count >= 0` CHECK 포함. 마이그레이션 SQL은 멱등(`IF NOT EXISTS`)이며 시작 시 advisory lock 아래에서 파일명 순으로 적용된다.
