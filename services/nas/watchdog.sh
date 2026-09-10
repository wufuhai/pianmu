#!/bin/bash
# 探活：8789 不通则重启 nasfetch。由 root crontab 调用。
set -euo pipefail
DIR="$(cd "$(dirname "$0")" && pwd)"
if curl -sf --max-time 3 "http://127.0.0.1:8789/health" >/dev/null 2>&1; then
  exit 0
fi
echo "$(date '+%F %T') nasfetch down, restarting" >>"$DIR/watchdog.log"
exec /bin/bash "$DIR/serve.sh"
