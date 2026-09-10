#!/bin/bash
# 安装开机自启 + 探活（须 root：sudo bash install-autostart.sh）
set -euo pipefail
DIR="$(cd "$(dirname "$0")" && pwd)"
if [ "$(id -u)" -ne 0 ]; then
  echo "请用: sudo bash $0" >&2
  exit 1
fi

chmod +x "$DIR/serve.sh" "$DIR/watchdog.sh" "$DIR/nasfetch" 2>/dev/null || true

# root：开机启动 + 每 5 分钟探活
tmp=$(mktemp)
crontab -l 2>/dev/null | grep -v 'pianmu-nas/serve.sh' | grep -v 'pianmu-nas/watchdog.sh' >"$tmp" || true
{
  echo "@reboot /bin/bash $DIR/serve.sh"
  echo "*/5 * * * * /bin/bash $DIR/watchdog.sh"
} >>"$tmp"
crontab "$tmp"
rm -f "$tmp"

# 去掉普通用户里冲突的 @reboot（避免非 root 抢端口 / 写 downloads）
if id 17817887760 >/dev/null 2>&1; then
  utmp=$(mktemp)
  crontab -u 17817887760 -l 2>/dev/null | grep -v 'pianmu-nas/serve.sh' | grep -v 'pianmu-nas/watchdog.sh' >"$utmp" || true
  crontab -u 17817887760 "$utmp" 2>/dev/null || true
  rm -f "$utmp"
fi

echo "已安装 root crontab:"
crontab -l | grep pianmu-nas || true
echo "开机将自动启动 nasfetch（写入片库）；挂掉后最多约 5 分钟由探活拉起。"
