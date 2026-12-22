#!/usr/bin/env bash
# 下载 LSPatch CLI（JingMatrix/LSPatch 的 lspatch.jar）并打印本地路径。
#
# 环境变量：
#   LSPATCH_VERSION  latest（默认）或具体 tag，如 v1.2
#   CACHE_DIR        缓存目录，默认 .cache/lspatch
#   GITHUB_TOKEN     可选，用于避免 GitHub API 限流
set -euo pipefail
cd "$(dirname "$0")/.."

VERSION="${LSPATCH_VERSION:-latest}"
CACHE_DIR="${CACHE_DIR:-.cache/lspatch}"
mkdir -p "$CACHE_DIR"

cached=$(find "$CACHE_DIR" -maxdepth 1 -name 'lspatch-*-release.jar' -print -quit 2>/dev/null || true)
if [ -n "${cached:-}" ]; then
  echo "$cached"
  exit 0
fi

if [ "$VERSION" = "latest" ]; then
  API="https://api.github.com/repos/JingMatrix/LSPatch/releases/latest"
else
  API="https://api.github.com/repos/JingMatrix/LSPatch/releases/tags/${VERSION}"
fi

json=$(curl -fsSL ${GITHUB_TOKEN:+-H "Authorization: Bearer ${GITHUB_TOKEN}"} \
        -H "Accept: application/vnd.github+json" "$API")

url=$(printf '%s' "$json" | python3 -c '
import json,sys
d=json.load(sys.stdin)
for a in d.get("assets",[]):
    n=a.get("name","")
    if n.startswith("lspatch-") and n.endswith("-release.jar"):
        print(a["browser_download_url"]); break
')

if [ -z "${url:-}" ]; then
  echo "找不到 lspatch 的 release jar（API: $API）" >&2
  exit 1
fi

out="$CACHE_DIR/$(basename "$url")"
echo "下载 $url" >&2
curl -fL --retry 3 -o "$out" "$url"
echo "$out"
