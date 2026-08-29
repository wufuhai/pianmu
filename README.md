# pianmu

局域网影视目录薄层：拉社区 `index.zip` / `update.zip`，本地搜索、按目录浏览，给出官方分享。

**不转存、不下载、不读阿里云 token。**  
片子进极空间仍走：官方阿里云客户端 → 「新影视资源库小能储存文件夹」 → 极空间官方网盘备份。

不要 fork 小雅。不要接已废掉的非官方 Open API，也不要用流传的 `client_id`。

接手开发请先读 [`AGENTS.md`](AGENTS.md)。家宽拓扑、部署命令、已知限制和下一步都在那里。

## 栈

- Go 单二进制 + 内嵌 HTML（无 CGO）
- SQLite：`modernc.org/sqlite`
- 部署：iStoreOS `10.0.0.200` 上的 Docker，端口 `8787`
- 本机对照：Windows `go run`，http://127.0.0.1:8787

## 目录行与海报

社区 index 行格式：

```
path#title#douban_id#rating#poster[#year...]
```

海报是豆瓣 URL，**不打进 zip**。入库时把大图压成 `s_ratio_poster`。列表卡片先占位，`data-poster` + `IntersectionObserver`，进视野再加载，并发约 4；`referrerpolicy=no-referrer`，失败保留占位。详情页只有一张海报，立即加载。`parts[5]` 若是 4 位年份会显示。

## 分享

条目路径对 `update.sql` 的 `mount_path` 做**最长前缀**匹配。社区 `refresh_token` 不入库。

「打开分享」进到挂载目录：

- 阿里云：`https://www.alipan.com/s/{id}/folder/{root_folder_id}`，有码带 `?pwd=`
- 条目页显示可复制的分享内相对路径
- **做不到单部 `file_id` 深链**（社区索引没有）
- **115 没有 folder 深链**，只能进分享根

115 / PikPak / 夸克不走阿里云转存。

## 本地（Windows）

Go 在 `C:\Users\wufuh\sdk\go\bin`。模块走 `goproxy.cn`。PowerShell **不要用 `&&`**。

```powershell
$env:PATH = "C:\Users\wufuh\sdk\go\bin;$env:PATH"
$env:GOPROXY = "https://goproxy.cn,direct"
go test ./internal/store ./internal/index
go run ./cmd/pianmu
```

打开 http://127.0.0.1:8787

第一次启动会拉 `index.zip` 和 `update.zip`。默认 `PIANMU_INDEX_URL` 是 `tvv.tw` 镜像，失败再试 `PIANMU_INDEX_MIRRORS` / 内置后备（`ghproxy.net`、GitHub 等）。`gitproxy.click` 会跳广告，不要用。

## 部署到 iStoreOS

不要在设备上编 Go。overlay 大约 2G，Docker Hub DNS 不通。本机交叉编译，再用 `deploy/` runtime 镜像（DaoCloud Alpine）。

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

打开 http://10.0.0.200:8787

根目录那份 `Dockerfile` 给磁盘宽裕的机器用（多阶段编译）。iStoreOS 只用 `deploy/`。

**不要提交** `data/`、`deploy/pianmu`、token、`aliyunpan_config`。仓库没有 origin，不要 push。

## 验收清单

- [ ] http://10.0.0.200:8787 能开，目录约三十多万条
- [ ] 搜索「霸王别姬」或「流浪地球」有结果
- [ ] 点分类能往下翻目录，默认阿里云
- [ ] 列表海报先占位，滚到视野才向豆瓣拉图；不要一页 60 张立刻请求
- [ ] 条目页海报立即出现；「打开分享」进挂载目录（阿里云带 `/folder/`，有码带 `?pwd=`）
- [ ] 分享内相对路径可复制
- [ ] pianmu **不会**转存或下载
- [ ] 转存目标仍是云盘「新影视资源库小能储存文件夹」
- [ ] 极空间官方备份仍是落盘主路径

出问题：

```bash
ssh istoreos "docker ps --filter name=pianmu; docker logs pianmu --tail 80"
```

## 已知限制 / 未做

- 没有真实文件体积
- 分享到不了单部 `file_id`
- 115 无 folder 深链
- 海报靠豆瓣 URL，失败就留占位
- Docker data-root 仍在 overlay，迁到 vda4（`/mnt/data`）未完成
- 没有 git origin，不能 push
