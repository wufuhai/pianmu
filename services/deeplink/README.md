# pianmu-deeplink

> **Monorepo：** 本目录在 [`pianmu`](../../) 仓库内，路径 `services/deeplink/`。独立仓库 `pianmu-deeplink` 已归档，以此处为准。

为片目补全官方分享**深链**（条目所在文件夹的 `folder_id`）的旁路扫描器。
**与片目的产品路径：** 片目只触发**单条**扫描（`POST /api/scan-item`），由本服务入队并用匿名分享 API 沿相对路径定位；不读阿里云 token，不进 pianmu 容器。  
查找步骤见 [`docs/resolve.md`](docs/resolve.md)。另有兴趣同步、面板粘贴整 folder URL 等运维能力。

设计：[`docs/design.md`](docs/design.md)、[`docs/mvp.md`](docs/mvp.md)、[`docs/schema.md`](docs/schema.md)。

## 要求

- Go 1.22+（本机：`C:\Users\wufuh\sdk\go\bin`）
- `CGO_ENABLED=0`
- 纯读 `items` / `shares`；只写 `deep_links`（短事务）

## 构建

```powershell
$env:PATH = "C:\Users\wufuh\sdk\go\bin;$env:PATH"
$env:GOPROXY = "https://goproxy.cn,direct"
$env:CGO_ENABLED = "0"
Set-Location C:\Users\wufuh\Projects\pianmu\services\deeplink
go test ./...
go build -o deeplink.exe ./cmd/deeplink
```

## 用法

环境变量（可选）：

- `PIANMU_DB` — pianmu SQLite 路径
- `PIANMU_DEEPLINK_DATA` — 本地队列目录（默认 `./data`，内含 `deeplink.db`）

### 单条扫描 API（供 pianmu 调用）

内网 `POST /api/scan-item`，JSON 如 `{"item_id":123}` 或 `{"path":"/电影/…"}`。  
将单条以最高优先入队；已在队列则提到优先并重新排队。返回 `ok` / `status` / `message`。  
如何匹配分享、剥文件名、逐级列目录：见 [`docs/resolve.md`](docs/resolve.md)。

### 1. 入队（P0：aliyun、评分≥8、有海报、已匹配阿里云分享、尚无深链）

只读 pianmu 业务表，写入本仓库 `./data/deeplink.db`：

```powershell
$env:PIANMU_DB = "C:\Users\wufuh\Projects\pianmu\data\pianmu.db"
$env:PIANMU_DEEPLINK_DATA = "C:\Users\wufuh\Projects\pianmu\services\deeplink\data"
.\deeplink.exe enqueue -limit 500
.\deeplink.exe status
```

### 2. 导出待填 CSV

```powershell
.\deeplink.exe export -o .\data\review.csv
```

CSV 含 `path`、`folder_id`（空）、`rel_path`、`share_url`（**不含**提取码）、`has_pwd`、`action`。  
在浏览器打开 `share_url`，按 `rel_path` 点进去，把地址栏 `/folder/` 后的 id 填进 `folder_id` 列。

`has_pwd=1` 时请到 pianmu 条目页复制提取码；提取码只存在本地 `deeplink.db` 的 `scan_jobs`，不要把该库提交进 git。

### 3. 写回 deep_links

**会改 pianmu.db 的 `deep_links` 表。** 建议先 dry-run：

```powershell
.\deeplink.exe commit -in .\data\review.csv -dry-run
.\deeplink.exe commit -in .\data\review.csv
```

`folder_id` 留空或 `root` 会删除该 path 的深链（与 pianmu `SetDeepLink` 一致）。

也可用最小 CSV：

```text
path,folder_id
/电影/中国/活着,xxxxxxxxxxxxxxxx
```

### 4. 状态

```powershell
.\deeplink.exe status
```

## 路径约定

与 pianmu 一致：`NormalizePath`、最长前缀 `ResolveShare`、`RelPath`；末段若像视频文件（`.mkv` 等）会剥掉，深链指向所在文件夹。  
挂载根上的条目（剥完后 RelPath 为空）入队为 `skipped`，无需深链。

## 不做（MVP）

- Playwright 全量爬取（仅留 `internal/scanner` stub）
- 115 / PikPak / 夸克
- 改 pianmu 业务代码或 Docker 镜像
