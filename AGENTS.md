# pianmu 接手说明（给 Cursor agent）

先读本文和 [`README.md`](README.md)。**不要重新问用户**家宽地址、转存流程、token 路径或「要不要做自动转存」。产品边界已经定死。过夜拍板见 [`NOTES.md`](NOTES.md)，若与本文冲突以本文为准。

用户说中文就用中文回复。PowerShell **不要用 `&&`**。不要 push（没有 origin）。不要改 git config。Windows 提交用 `git commit -m "msg"`。

## 产品（不要加码）

pianmu 是局域网目录**薄层**：拉社区 index/update、搜索、浏览、给出官方分享。

- **不转存、不下载、不读阿里云 token。**
- 不要做自动转存，不要接阿里云开放平台 / 已废 Open API / 流传 `client_id`。
- 不要 fork 小雅，不要把 pianmu 做成网盘客户端。
- 转存路径（人手）：官方阿里云客户端 → 「新影视资源库小能储存文件夹」 → 极空间官方网盘备份落盘。
- 115 / PikPak / 夸克只给官方分享链接，**不走阿里云转存**。

## 家宽拓扑

SSH 别名已在用户本机配置好，直接用。

| 机器 | 地址 | 登录 | 用途 |
|---|---|---|---|
| OpenWrt | 10.0.0.2 | `ssh openwrt` | 路由 |
| HAOS | 10.0.0.3 | `ssh haos` | Home Assistant |
| 极空间 Z4Pro | 10.0.0.100 | `ssh zspace`（port **10000**，用户 `17817887760`） | NAS、阿里云同步配置、网盘备份落盘 |
| iStoreOS | 10.0.0.200 | `ssh istoreos` | **pianmu Docker :8787** |

阿里云配置在 NAS，约 3KB：

`/tmp/zfsv3/sata11/17817887760/data/docker/aliyunpan-sync/aliyunpan_config.json`

**确认文件在即可。不要读内容进聊天，不要拷进仓库或容器。**

本机对照：http://127.0.0.1:8787  
线上：http://10.0.0.200:8787

## 代码地图

```
cmd/pianmu/main.go          入口；有本地 update.zip 则启动时重灌分享
internal/index/index.go     拉 version.txt / index.zip；parseLine
internal/index/storages.go  拉 update.zip；解析 x_storages，丢掉 refresh_token
internal/store/store.go     SQLite、分享最长前缀、ShareDeepURL
internal/store/browse.go    分类 / 目录浏览 / 高分推荐
internal/store/source.go    来源标签、PosterThumb、评分校验
internal/web/               HTTP + 内嵌 templates
deploy/                     iStoreOS runtime 镜像（不要在设备上编 Go）
```

栈：Go 1.22 + `modernc.org/sqlite` + 内嵌 HTML，**无 CGO**。模块名 `pianmu`。

环境变量：

- `PIANMU_ADDR` 默认 `:8787`；**Windows 本机默认 `127.0.0.1:8787`**，避免每次新 exe 弹防火墙。不要在本机用 `:8787` 除非真要对外听。
- `PIANMU_DATA` 默认 `./data`（容器里 `/data`）
- `PIANMU_INDEX_URL` 默认 `https://tvv.tw/https://raw.githubusercontent.com/xiaoyaDev/data/main`
- `PIANMU_INDEX_MIRRORS` 逗号追加备用源
- `PIANMU_PUBLIC=1` 关掉 `/admin*`（排除、更新目录、改频率、定位扫描等；默认私网来源可管理；Docker 桥接 IP 也算内网）
- `PIANMU_REFRESH_INTERVAL` 默认 `168h`（每周）。只接受 `24h`/`72h`/`168h`/`336h`/`720h`/`off`（或 `never`/`0`）；页面保存的值优先
- `PIANMU_REFRESH_HOUR` 默认 `3`（本地时区凌晨 3 点窗口自动拉目录）
- `PIANMU_DEEPLINK_URL` 旁路扫描器根地址（如 `http://10.0.0.200:8788`）。管理页无深链时可「帮我定位文件夹」：`POST /admin/deeplink-scan`（form `id`）代理到 deeplink `POST /api/scan-item`，**只入队这一条**，不整分享扫。查找逻辑见旁路仓库 `docs/resolve.md`。
- `PIANMU_NAS_URL` NAS 落盘旁路（如 `http://10.0.0.100:8789`）。内网条目页「下载到 NAS」：`POST /admin/nas-fetch` 代理到 nasfetch `POST /api/jobs`。只转存这一条到独立文件夹，再由官方 aliyunpan CLI 下载。**不会**整库 save。看片不走极空间网页（5055 / zconnect.cn）；用 WebDAV 或极空间影视 App。完成后记 NAS 本机路径即可。

管理入口（内网限定，书签即可；公网页不放链接）：`http://127.0.0.1:8787/admin`。含目录更新、排除列表。条目页 `/item` 内网可直接改 folder_id、帮我定位；排除仍在 `/admin/item?id=`。

index 行：`path#title#douban_id#rating#poster[#year...]`。`parts[5]` 是 4 位数字才当年份。海报 URL 入库前走 `store.PosterThumb`（`/photo/l|raw|m/` → `s_ratio_poster`）。

分享：`ResolveShare` 对 `mount_path` 最长前缀。阿里云 URL：`/s/{id}/folder/{root_folder_id}`，有码 `?pwd=`。`root` 当空。115 只用 `/s/{code}`，忽略 folder。PikPak 有 folder 时是 `/s/{id}/{folder}`。条目页展示可复制 `RelPath`。

**已知做不到：** 社区索引没有单部 `file_id`，官方网页也不能按路径跳到那一个文件。页面上的提示不要删。

海报：列表不要写 `<img src>`。用占位 + `data-poster`，`internal/web/templates/lazy.html` 里 IntersectionObserver，并发 4，`referrerpolicy=no-referrer`，失败留占位。详情页一张图可以立刻 `src`。不要把海报打进 zip，不要用非官方豆瓣/Open API。

浏览一页 60 条。首页推荐：阿里云、8 分以上、有海报。

## 本机（Windows）

Go：`C:\Users\wufuh\sdk\go\bin`（1.22.10，装在用户目录，不是系统 winget）。

```powershell
$env:PATH = "C:\Users\wufuh\sdk\go\bin;$env:PATH"
$env:GOPROXY = "https://goproxy.cn,direct"
Remove-Item Env:GOOS -ErrorAction SilentlyContinue
Remove-Item Env:GOARCH -ErrorAction SilentlyContinue
go test ./internal/store ./internal/index ./internal/web
go run ./cmd/pianmu
```

本机监听已是 `127.0.0.1:8787`，一般不会再弹「允许访问」。不要改回 `:8787` 做对照。`go test` 用 httptest，不会听 8787。

8787 被旧 `go run` 占用时，先停再启：

```powershell
Get-NetTCPConnection -LocalPort 8787 -ErrorAction SilentlyContinue | ForEach-Object { Stop-Process -Id $_.OwningProcess -Force -ErrorAction SilentlyContinue }
```

## iStoreOS / Docker

- **不要在设备上装 Go 或拉 `golang` 镜像。** overlay 大约 2G。
- Docker Hub（`registry-1.docker.io`）DNS 不通。基础镜像走 `docker.m.daocloud.io`。
- `deploy/Dockerfile` 是 runtime：拷已经编好的 `pianmu` 二进制 + DaoCloud Alpine 3.20。
- 根目录 `Dockerfile` 是多阶段编译，给磁盘宽裕的机器；**iStoreOS 不要用它**。

vda4 已扩到约 32G，挂 `/mnt/data`，fstab 已加。  
Docker data-root **仍在 overlay**：`/overlay/upper/opt/docker`（即 `/opt/docker`）。  
旧数据：`/mnt/data/docker.bak-202503`。**未经用户确认不要删，也不要擅自把 Docker 迁过去。** 迁 vda4 是未完成项，不是几分钟能安全做完的事。

交叉编译 + 发布：

```powershell
$env:PATH = "C:\Users\wufuh\sdk\go\bin;$env:PATH"
$env:GOPROXY = "https://goproxy.cn,direct"
$env:CGO_ENABLED = "0"
$env:GOOS = "linux"
$env:GOARCH = "amd64"
go build -o deploy/pianmu ./cmd/pianmu
scp deploy/Dockerfile,deploy/docker-compose.yml,deploy/pianmu istoreos:/root/pianmu/
ssh istoreos "cd /root/pianmu && docker compose up -d --build --force-recreate"
```

验证：本机与 `http://10.0.0.200:8787`、`/health` 都应为新版本。查日志：`ssh istoreos "docker logs pianmu --tail 80"`。

## Git

- 主分支 `master`。没有 remote / origin，**不要 push**。
- `.gitignore` 已排除 `/data/`、`/tmp/`、`/deploy/pianmu`、`*.exe`。
- 不要提交 token、完整分享列表、`aliyunpan_config`。
- 用户说「收尾 / 提交」才 commit。信息风格看最近 log：一句英文，写原因。

## 未完成 / 下一步（不要擅自开做）

1. **单部深链做不到** — 缺 `file_id`。页面提示 + 可复制相对路径就是最终方案。不要为这个去读阿里云 token。
2. **Docker 迁到 vda4 未完成** — data-root 仍在 overlay。未确认不要动 `/mnt/data/docker.bak-202503`，不要改 dockerd data-root。
3. **无 origin，不能 push。**
4. **第三方盘不走阿里云转存** — 115/PikPak 只给链接。
5. 个别 Alias / 对不上 `mount_path` 的条目会显示「没有匹配到分享挂载」，这是数据问题不是 bug。

可以顺手做的：文案、年份展示、验收清单、海报失败体验、测试。不要新开大功能。
