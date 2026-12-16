#!/usr/bin/env bash
set -euo pipefail
repo_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${repo_dir}"
if [[ -z "${TEST_DATABASE_URL:-}" ]]; then
  echo '请配置一次性 PostgreSQL 地址 TEST_DATABASE_URL；拒绝跳过数据库集成测试。' >&2
  exit 1
fi
go vet ./...
go test -race -count=1 ./...
