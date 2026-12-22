#!/usr/bin/env bash
# 把本模块嵌入目标 APK，产出「独立运行版」（LSPatch 集成模式，不需要 LSPatch 管理器）。
#
# 用法： scripts/patch-standalone.sh <原始 APK> <模块 APK> [输出目录]
# 环境变量：
#   LSPATCH_JAR     已有的 lspatch.jar 路径（不填则自动下载）
#   SIG_BYPASS_LV   签名绕过等级，默认 2（UU远程 会校验 apk_signatures，0 会弹「非官方版本」）
#   KEYSTORE / KS_PASS / KS_ALIAS / KEY_PASS  默认读 keystore.properties
set -euo pipefail
cd "$(dirname "$0")/.."

ORIGIN_APK=${1:?用法: patch-standalone.sh <原始 APK> <模块 APK> [输出目录]}
MODULE_APK=${2:?缺少模块 APK}
OUT_DIR=${3:-dist}

[ -f "$ORIGIN_APK" ] || { echo "找不到原始 APK: $ORIGIN_APK" >&2; exit 1; }
[ -f "$MODULE_APK" ] || { echo "找不到模块 APK: $MODULE_APK" >&2; exit 1; }
mkdir -p "$OUT_DIR"

JAVA_MAJOR=$(java -XshowSettings:properties -version 2>&1 | awk -F'= ' '/java.specification.version/{print $2}' | tr -d ' ')
if [ -z "${JAVA_MAJOR:-}" ]; then
  JAVA_MAJOR=$(java -version 2>&1 | awk -F'"' '/version/{print $2}' | cut -d. -f1)
fi
if [ "${JAVA_MAJOR:-0}" -lt 21 ]; then
  echo "LSPatch CLI 需要 JDK 21+，当前为 ${JAVA_MAJOR:-未知}（可设置 JAVA_HOME 指向 JDK 21）" >&2
  exit 1
fi

if [ -z "${LSPATCH_JAR:-}" ]; then
  LSPATCH_JAR=$(scripts/fetch-lspatch.sh)
fi

KEYSTORE=${KEYSTORE:-$(sed -n 's/^storeFile=//p' keystore.properties)}
KS_PASS=${KS_PASS:-$(sed -n 's/^storePassword=//p' keystore.properties)}
KS_ALIAS=${KS_ALIAS:-$(sed -n 's/^keyAlias=//p' keystore.properties)}
KEY_PASS=${KEY_PASS:-$(sed -n 's/^keyPassword=//p' keystore.properties)}

echo "==> LSPatch: $LSPATCH_JAR"
echo "==> 原始 APK: $ORIGIN_APK"
echo "==> 模块 APK: $MODULE_APK"
echo "==> 签名: $KEYSTORE (alias=$KS_ALIAS)"

java -jar "$LSPATCH_JAR" "$ORIGIN_APK" \
  -m "$MODULE_APK" \
  -o "$OUT_DIR" \
  -f \
  -l "${SIG_BYPASS_LV:-2}" \
  -k "$KEYSTORE" "$KS_PASS" "$KS_ALIAS" "$KEY_PASS"

patched=$(find "$OUT_DIR" -maxdepth 1 -name '*-lspatched.apk' -print -quit)
[ -n "${patched:-}" ] || { echo "没有生成 *-lspatched.apk" >&2; exit 1; }
echo "$patched"
