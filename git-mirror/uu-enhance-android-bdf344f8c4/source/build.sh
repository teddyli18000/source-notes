#!/usr/bin/env bash
# 构建 LSPosed 模块 APK（libxposed API 102）
set -euo pipefail
cd "$(dirname "$0")"

GRADLE_BIN="${GRADLE_BIN:-}"
if [ -z "$GRADLE_BIN" ]; then
  if command -v gradle >/dev/null 2>&1; then
    GRADLE_BIN="$(command -v gradle)"
  else
    GRADLE_BIN="$(ls -d "$HOME"/.gradle/wrapper/dists/gradle-*-bin/*/gradle-*/bin/gradle 2>/dev/null | sort -V | tail -1)"
  fi
fi
[ -n "${GRADLE_BIN:-}" ] || { echo "找不到 gradle，请设置 GRADLE_BIN"; exit 1; }

"$GRADLE_BIN" --no-daemon :app:assembleRelease
echo
echo "产物: app/build/outputs/apk/release/app-release.apk"
