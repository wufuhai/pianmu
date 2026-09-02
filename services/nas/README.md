# pianmu-nas

> **Monorepo：** 本目录在 [`pianmu`](../../) 仓库内，路径 `services/nas/`。

pianmu 的 NAS 落盘旁路：单条转存到自己的阿里云资源库独立文件夹，再用官方 aliyunpan CLI 下载到极空间。

**不会**调用 `aliyunpan save`（那会转存整个分享根目录）。

## 运行

```powershell
$env:PATH = "C:\Users\wufuh\sdk\go\bin;$env:PATH"
$env:GOPROXY = "https://goproxy.cn,direct"
go test ./...
go run ./cmd/nasfetch serve -addr 127.0.0.1:8789
```

Z4Pro 交叉编译：

```powershell
$env:CGO_ENABLED = "0"
$env:GOOS = "linux"
$env:GOARCH = "amd64"
go build -o nasfetch ./cmd/nasfetch
```

环境变量见 `AGENTS.md`。面板：`http://10.0.0.100:8789`（内网）；设置与 CLI 安装：`/settings`。
