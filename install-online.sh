#!/usr/bin/env bash
# 一键在线安装：从 GitHub Release 下载最新版并运行 install.sh
# 用法: REPO=你的用户名/gv-mail-backend bash install-online.sh
set -euo pipefail
REPO="${REPO:-psen888/gv-mail-backend}"
case "$(uname -m)" in
  x86_64|amd64) ARCH=amd64 ;;
  aarch64|arm64) ARCH=arm64 ;;
  *) echo "不支持的架构: $(uname -m)"; exit 1 ;;
esac
TMP="$(mktemp -d)"
cd "$TMP"
BASE="https://github.com/$REPO/releases/latest/download"
echo "下载 gv-mail-backend ($ARCH) ..."
curl -fsSL "$BASE/gv-mail-backend-linux-$ARCH" -o gv-mail-backend
curl -fsSL "$BASE/install.sh" -o install.sh
curl -fsSL "$BASE/gv-mail-backend.service" -o gv-mail-backend.service
chmod +x gv-mail-backend install.sh
bash install.sh </dev/tty
