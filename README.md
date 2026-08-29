# pianmu

局域网影视目录薄层：拉社区 `index.zip`、本地搜索、打开条目。  
不转存、不下载。片子进极空间仍走阿里云官方客户端 + 极空间网盘备份。

## 栈

- Go 单二进制
- SQLite（`modernc.org/sqlite`，无 CGO）
- Docker 多阶段 Alpine 镜像
- 部署目标：iStoreOS `10.0.0.200`

## 本地

Windows 可用用户目录里的 Go：`C:\Users\wufuh\sdk\go\bin`。模块走 `goproxy.cn`。

```powershell
$env:GOPROXY = "https://goproxy.cn,direct"
$env:PATH = "C:\Users\wufuh\sdk\go\bin;$env:PATH"
go test ./...
go run ./cmd/pianmu
```

打开 http://127.0.0.1:8787

第一次启动会拉 `index.zip` 和 `update.zip`。默认走 `tvv.tw` 镜像，失败再试 `ghproxy.net` / GitHub。

## iStoreOS

overlay 空间不大，不要在设备上拉 `golang` 镜像编译。本机交叉编译后用 `deploy/`：

```powershell
$env:PATH = "C:\Users\wufuh\sdk\go\bin;$env:PATH"
$env:CGO_ENABLED = "0"
$env:GOOS = "linux"
$env:GOARCH = "amd64"
go build -o deploy/pianmu ./cmd/pianmu
scp deploy/Dockerfile,deploy/docker-compose.yml,deploy/pianmu istoreos:/root/pianmu/
ssh istoreos "cd /root/pianmu && docker compose up -d --build"
```

打开 http://10.0.0.200:8787

`PIANMU_INDEX_MIRRORS` 可逗号追加备用源。

根目录那份 `Dockerfile` 给磁盘宽裕的机器用（多阶段编译）。

## 范围

已做：拉 `index.zip` + `update.zip`、搜索、按最长挂载路径匹配分享、打开 `alipan.com/s/...`。  
转存和进极空间仍用手点官方客户端 + 已配置的网盘备份。
