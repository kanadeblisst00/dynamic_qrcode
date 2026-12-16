#!/usr/bin/env bash
set -euo pipefail
if [[ $# -lt 1 || $# -gt 2 || ( $# == 2 && "$2" != --smoke-only ) ]]; then
  echo '用法：bash scripts/test_in_docker.sh <应用镜像> [--smoke-only]' >&2
  exit 1
fi
app_image="$1"
base_image="${GO_BASE_IMAGE:-golang:1.27.2-alpine}"
repo_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
docker image inspect "${app_image}" >/dev/null
docker image inspect "${base_image}" >/dev/null

resource_dir="$(mktemp -d "${TMPDIR:-/tmp}/dq-regression.XXXXXXXX")"
resource_name="dq-test-$(basename "${resource_dir}" | tr '[:upper:].' '[:lower:]-')"
network_name="${resource_name}-network"
pg_name="${resource_name}-postgres"
app_name="${resource_name}-app"
test_image="${resource_name}-go-tests"

cleanup() {
  docker rm -fv "${app_name}" "${pg_name}" >/dev/null 2>&1 || true
  docker network rm "${network_name}" >/dev/null 2>&1 || true
  docker image rm "${test_image}" >/dev/null 2>&1 || true
  rmdir "${resource_dir}" 2>/dev/null || true
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

docker build --pull=false --target test --tag "${test_image}" "${repo_dir}"
docker network create "${network_name}" >/dev/null

docker run -d --pull=never --name "${pg_name}" --network "${network_name}" \
  --network-alias test-postgres --entrypoint bash "${test_image}" -euo pipefail -c '
    mkdir -p /tmp/pgdata /run/postgresql
    chown -R postgres:postgres /tmp/pgdata /run/postgresql
    su-exec postgres initdb -D /tmp/pgdata --auth=trust --username=postgres --encoding=UTF8 >/dev/null
    printf "host all all 0.0.0.0/0 trust\nhost all all ::/0 trust\n" >> /tmp/pgdata/pg_hba.conf
    exec su-exec postgres postgres -D /tmp/pgdata \
      -c listen_addresses=* \
      -c unix_socket_directories=/run/postgresql \
      -c fsync=off \
      -c synchronous_commit=off
  ' >/dev/null

pg_ready=false
for attempt in {1..30}; do
  if docker exec "${pg_name}" pg_isready -h 127.0.0.1 -U postgres >/dev/null 2>&1; then
    pg_ready=true
    break
  fi
  sleep 1
done
if [[ "${pg_ready}" != true ]]; then
  docker logs "${pg_name}" || true
  echo '隔离 PostgreSQL 未就绪。' >&2
  exit 1
fi

docker exec "${pg_name}" su-exec postgres createdb -U postgres ylb_smoke >/dev/null

if [[ "${2:-}" != --smoke-only ]]; then
  docker exec "${pg_name}" su-exec postgres createdb -U postgres ylb_test >/dev/null
  docker run --rm --pull=never --network "${network_name}" \
    --env TEST_DATABASE_URL="postgresql://postgres@test-postgres:5432/ylb_test?sslmode=disable" \
    "${test_image}"
fi

docker run -d --pull=never --name "${app_name}" --network "${network_name}" \
  --network-alias test-app \
  --env ADDR=0.0.0.0:8080 \
  --env DATABASE_URL="postgresql://postgres@test-postgres:5432/ylb_smoke?sslmode=disable" \
  --env PUBLIC_URL=http://test-app:8080 \
  --env SETUP_TOKEN=isolated-smoke-token \
  "${app_image}" >/dev/null

app_ready=false
for attempt in {1..30}; do
  if docker exec "${pg_name}" curl -fsS http://test-app:8080/healthz 2>/dev/null | python3 -c 'import json,sys; assert json.load(sys.stdin)["status"] == "ok"' 2>/dev/null; then
    app_ready=true
    break
  fi
  sleep 1
done
if [[ "${app_ready}" != true ]]; then
  docker logs "${app_name}" || true
  exit 1
fi

docker exec "${pg_name}" curl -fsS http://test-app:8080/ | python3 -c 'import sys; assert "码枢" in sys.stdin.read()'
docker exec "${pg_name}" curl -fsS http://test-app:8080/api/state | python3 -c 'import json,sys; d=json.load(sys.stdin); assert d["Ready"] is False and d["SetupToken"] is True and d["Base"] == "http://test-app:8080"'
