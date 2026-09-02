#!/bin/bash
# Run on Z4Pro as root (sudo bash serve.sh). Tokens stay in ALIYUNPAN_CONFIG_DIR.
set -euo pipefail
DIR="$(cd "$(dirname "$0")" && pwd)"
export ALIYUNPAN_CONFIG_DIR=/tmp/zfsv3/sata11/17817887760/data/docker/aliyunpan-sync
export PIANMU_NAS_BIN=/tmp/zfsv3/sata11/17817887760/data/docker/aliyunpan-sync/aliyunpan-v0.4.0-linux-amd64/aliyunpan
# 影视资源 为 root 所有；无 sudo 时落到本目录 downloads，有 root 时写入片库。
if [ "$(id -u)" -eq 0 ]; then
  export PIANMU_NAS_SAVE_DIR=/tmp/zfsv3/sata11/17817887760/data/影视资源
else
  export PIANMU_NAS_SAVE_DIR="$DIR/downloads"
  mkdir -p "$PIANMU_NAS_SAVE_DIR"
fi
export PIANMU_NAS_PAN_DIR=/新影视资源库小能储存文件夹
export PIANMU_NAS_ADDR=:8789
export PIANMU_NAS_DATA="$DIR"
cd "$DIR"

if [ -f nasfetch.pid ]; then
  old=$(cat nasfetch.pid || true)
  if [ -n "${old:-}" ] && kill -0 "$old" 2>/dev/null; then
    kill "$old" || true
    sleep 1
  fi
fi

nohup "$DIR/nasfetch" serve >>"$DIR/nasfetch.log" 2>&1 &
echo $! >nasfetch.pid
echo "nasfetch pid=$(cat nasfetch.pid) log=$DIR/nasfetch.log"
