# 单条深链：deeplink 如何找到资源

## 最终分工（已定）

| 项目 | 做什么 | 不做什么 |
|---|---|---|
| **pianmu（片目）** | 内网条目页点「帮我定位文件夹」→ `POST /deeplink-scan`（`id`）→ 代理调 deeplink | **不再**整分享 `/folder/{id}` 入队扫描 |
| **pianmu-deeplink** | `POST /api/scan-item` 入队**这一条**；worker 用匿名分享 API 沿目录走，写出 `deep_links` | 不读阿里云 token；不改 `items`/`shares` |

```
片目浏览器
  → POST :8787/deeplink-scan  (form: id=<item_id>)
  → pianmu 服务端 POST :8788/api/scan-item  {item_id, path, title, source}
  → deeplink 入队 (priority=hot) → **当场 RunNow 解析** → 写 pianmu.deep_links
  （批量 folder 扫仍走后台 worker，约 12s 间隔限速）
```
deeplink 面板上「粘贴分享文件夹 URL」仍可整挂载扫，那是运维旁路，**片目产品路径不走这条**。

---

## 入队时：如何认出「这条」对应哪个分享

`flow.EnqueueItem` / `enqueueOne`：

1. **规范化路径**  
   `NormalizePath(item.path)` → 如 `/电影/中国/活着.mkv`（去 `./`、反斜杠、`.`/`..`）。

2. **已有深链则跳过**  
   查 `deep_links`；有则 `have_dl`，清兴趣记录。

3. **最长前缀匹配挂载**（与片目 `ResolveShare` 一致）  
   在 `shares` 里找 `mount_path` 最长前缀，得到：
   - `share_id` / `share_pwd`
   - `root_folder_id`（分享挂载根在网盘里的 folder id）
   - `driver`（须为阿里云系，否则 `bad_driver`）

4. **算出相对目录 `RelPath`（剥文件名）**  
   `DirRelPath(path, mount_path)`：
   - 先 `RelPath` = 路径去掉挂载前缀  
   - 若末段像媒体文件（`.mkv` / `.mp4` …）则**剥掉**，深链指向**所在文件夹**（官方分享 URL 没有稳定 file 级深链）

   例：

   | items.path | mount | RelPath（入队） |
   |---|---|---|
   | `/电影/中国/活着.mkv` | `/电影` | `中国` |
   | `/电影/中国/活着/第1集.mkv` | `/电影` | `中国/活着` |
   | `/电影/某片`（无后缀，即目录） | `/电影` | `某片` |
   | 正好等于挂载根 | `/电影` | ``（空）→ 可直接用 `root_folder_id` 写深链） |

5. **写入本地 `scan_jobs`**  
   保存 `path, share_id, root_folder_id, rel_path, priority=hot`；已在队则 `BumpHot` 提到优先。

---

## Worker：如何在分享里「走到」那个文件夹

`worker.process` → `aliyunshare.Client.ResolveDir`（**匿名**分享接口，不读开放平台 token）：

1. `get_share_token(share_id, share_pwd)` 拿到临时 `x-share-token`。
2. 起点 = 任务里的 `root_folder_id`（挂载根）；若任务挂在 folder-run 上则用 run 的 folder。
3. 把 `rel_path` 按 `/` 拆成目录名段，例如 `中国/活着` → `["中国","活着"]`。
4. **逐段列目录**：对当前 folder 调 `list_by_share`，在**子文件夹**里按名称精确匹配，失败再大小写不敏感匹配。
5. 每命中一层，把当前 id 换成该子文件夹的 `file_id`，继续下一段。
6. 走完所有段 → 最终 `folder_id`：
   - `SetDeepLink(path, folder_id)` 写入 pianmu
   - 任务标 `ok`

失败会记 `error_code`（如 `not_found` / `share_invalid` / `auth_required` / `rate_limited` / `captcha_blocked`），面板「失败原因」列展示中文说明。

限速：默认约每条间隔 12s，列目录中间还有短 pause，降低风控。

---

## 片目打开时用什么

写入后片目仍用：

`ShareDeepURL(driver, share_id, folder_id, pwd)`  
→ `https://www.alipan.com/s/{share_id}/folder/{folder_id}`

即：**打开到该片所在文件夹**；若目录里很多文件，页面上的「文件名」复制 + Ctrl+F 仍是定位单文件的最终方案（缺 `file_id`，官方分享链做不到单文件直达）。

---

## 相关代码

| 步骤 | 位置 |
|---|---|
| 片目代理入队 | `pianmu/internal/web/deeplink_scan.go` → `/api/scan-item` |
| 单条入队 | `pianmu-deeplink/internal/flow/enqueue_item.go` |
| 路径 / RelPath | `pianmu-deeplink/internal/pathx` |
| 领取与解析 | `pianmu-deeplink/internal/worker` |
| 匿名分享走目录 | `pianmu-deeplink/internal/aliyunshare` |
