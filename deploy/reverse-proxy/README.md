# 统一入口（方案 A）

浏览器只记 `http://10.0.0.200:8787`：

| 路径 | 后端 |
|---|---|
| `/` | pianmu `127.0.0.1:18787` |
| `/_deeplink/` | deeplink `127.0.0.1:8788` |
| `/_nas/` | nasfetch `10.0.0.100:8789` |

## iStoreOS 启用步骤

1. **pianmu** `deploy/docker-compose.yml`：`PIANMU_ADDR=127.0.0.1:18787`，去掉 `ports: 8787` 或只绑 loopback。
2. 增加环境变量（管理页链接走同源路径；服务端代理仍用内网 URL）：
   - `PIANMU_DEEPLINK_URL=http://127.0.0.1:8788`
   - `PIANMU_DEEPLINK_PUBLIC_PATH=/_deeplink`
   - `PIANMU_NAS_URL=http://10.0.0.100:8789`
   - `PIANMU_NAS_PUBLIC_PATH=/_nas`
3. 本目录：`docker compose up -d`（Caddy `network_mode: host` 监听 `:8787`）。

deeplink / nas 部署方式不变，只是用户不再直接记 8788/8789。
