# pianmu-deeplink 功能设计

旁路深链扫描器：按社区目录相对路径，在官方分享内定位深层 `folder_id`，写回 pianmu 的 `deep_links` 表。浏览器自动化与扫描逻辑**不进** pianmu Docker。

## 1. 目标

- 为已匹配阿里云分享的条目，补全可打开的深层文件夹深链（`/s/{share_id}/folder/{folder_id}`）。
- 与 pianmu 路径规则一致：`NormalizePath` + `ResolveShare` 最长前缀 + `RelPath`。
- 可断点续跑、可限速、可人工复核；失败有明确状态，不污染 index。
- 写库只碰 `deep_links`（或导出 SQL / 调用等价 API），**不改** `items` / `shares` 内容。

## 2. 非目标

- 不转存、不下载、不读阿里云开放平台 token / 已废 Open API / 流传 `client_id`。
- 不做网盘客户端；不 fork 小雅；不改 pianmu 产品边界。
- 不把 Chromium / Playwright 塞进 pianmu 容器。
- MVP 不做 115 / PikPak / 夸克深链（那些盘的 URL 形态不同，且 pianmu 对 115 本就不拼 folder）。
- 不保证「单文件」深链：社区索引没有 `file_id`；目标是**该条目所在文件夹**（RelPath 末级目录；若 RelPath 指向文件名，取父目录）。
- 不保证官方网页对任意路径永久可跳；分享失效、目录改名、同名歧义都属预期失败。

## 3. 与 pianmu 的边界

| 职责 | pianmu | pianmu-deeplink |
|---|---|---|
| 拉 index / update、搜索浏览 | ✅ | ❌ 只读 DB |
| 展示分享 / 深链 / 「帮我定位」按钮 | ✅ | ❌ |
| **按条目触发**单条深链扫描 | 代理 `POST /api/scan-item` | ✅ 入队 + worker |
| 运维粘贴整分享 folder URL 批量扫 | ❌ | ✅ 面板旁路（产品路径不用） |
| 读阿里云 token / 转存 | ❌ | ❌ |

**产品约定（2026-08）：** 片目侧**只**触发单条记录扫描，不再把整挂载 `folder` 丢给扫描器。查找算法见 [`resolve.md`](resolve.md)。

**契约（与现有 pianmu 一致）：**

- 路径键 = `NormalizePath(item.path)`（`/` 开头、去 `./`、反斜杠归一、清 `.`/`..`）。
- `folder_id` = 阿里云地址栏 `/folder/` 后的 id；空串 / `root` 表示清除。
- `deep_links` 不随 index 全量替换清空。
- 打开 URL 由 pianmu `ShareDeepURL(driver, share_id, folder_id, pwd)` 拼装；扫描器只需产出 `(path, folder_id)`。

**读 pianmu.db 时：**

- **读**：`items`、`shares`、已有 `deep_links`（用于跳过/复验）、可选 excludes。
- **写**：仅 `INSERT/UPDATE/DELETE deep_links`；或生成 `.sql` / JSONL 由人手或旁路脚本导入。
- 使用 SQLite `busy_timeout` + 短事务；避免长事务锁住 pianmu Web。

## 4. 输入从哪来

### 4.1 主路径：直接打开 pianmu.db

默认挂载或复制线上 `/data/pianmu.db`（WAL 模式下优先**只读副本**或 `VACUUM INTO` 快照做入队；写回仍连主库或导出文件）。

配置示例（概念）：

```text
PIANMU_DB=\\path\to\pianmu.db   # 或本机 ./data/pianmu.db
SCAN_SOURCE=aliyun
SCAN_DRIVER_CONTAINS=Aliyundrive   # shares.driver 过滤
```

### 4.2 入队优先级（建议）

与首页推荐对齐，分波次，避免一上来全库扫爆：

| 波次 | 条件 | 说明 |
|---|---|---|
| P0 | `source=aliyun` 且评分 ≥ 8.0 且有海报 且已匹配分享 且尚无深链 | 首页高分推荐同款 |
| P1 | 阿里云 + 有海报 + 无深链 | 扩大覆盖 |
| P2 | 阿里云 + 有 RelPath + 无深链 | 其余有挂载条目 |
| P3 | 已有深链但超过 TTL（如 90 天） | 复验：分享是否仍有效、folder 是否还在 |

可选过滤：

- 按 `category` / 挂载前缀队列（如先 `/电影/中国`，再 `/电视剧`）。
- 跳过 `excludes` 命中路径（若 DB 有表）。
- `RelPath` 为空（条目即在挂载根）→ 深链即 `root_folder_id`，可**不经浏览器**直接写入或跳过。

### 4.3 备选输入

- pianmu 导出任务 CSV/JSONL：`path, mount_path, share_id, share_pwd, root_folder_id, rel_path`。
- 人工粘贴一批 path，只扫指定列表。

## 5. 数据流

```text
┌─────────────┐   读 items+shares    ┌──────────────────┐
│  pianmu.db  │ ──────────────────► │  入队 / 本地队列  │
└─────────────┘                      └────────┬─────────┘
                                              │
                     ┌────────────────────────▼────────────────────────┐
                     │  Worker：按 RelPath 在分享内定位 folder_id        │
                     │  A) Playwright 官方页逐层点目录（有风控）          │
                     │  B) 半自动：导出待确认列表，人手填 folder_id       │
                     └────────────────────────┬────────────────────────┘
                                              │
              ┌───────────────┬───────────────┼───────────────┐
              ▼               ▼               ▼               ▼
           ok 写库      needs_review     not_found/…      rate_limited
              │               │               │               │
              ▼               ▼               ▼               ▼
     deep_links UPSERT   人工队列 UI     记失败状态        退避重试
     (path→folder_id)    / 导出清单      不写脏数据
```

### 5.1 从 mount + RelPath 推到深链

1. `NormalizePath(item.path)`。
2. 与 pianmu 相同：对 `shares` 做**最长前缀**匹配 → `Share`。
3. `rel = RelPath(itemPath, mountPath)`。
4. 起点 folder = `root_folder_id`（空或 `root` 视为分享根）。
5. 将 `rel` 按 `/` 切段。若最后一段像文件名（含常见后缀 `.mkv`/`.mp4`/… 或社区行本就是文件路径），**丢弃末段**，只保留目录段。
6. 从起点开始，对每一段在**当前文件夹的子项**中查找同名目录：
   - 唯一匹配 → 进入该目录，记下其 `folder_id`。
   - 零匹配 → `not_found`。
   - 多匹配（同名）→ `ambiguous`，进人工复核。
7. 走完所有目录段后的 `folder_id` 即为深链目标。
8. 组装校验 URL（不入库 URL，只入库 id）：  
   `https://www.alipan.com/s/{share_id}/folder/{folder_id}?pwd=...`

**实现手段（二选一或并存）：**

| 模式 | 做法 | 风险 | 适用 |
|---|---|---|---|
| **半自动（MVP 默认）** | Worker 打开分享根，列出/导出路径候选；或生成「待人工确认」清单（path、RelPath、建议打开 URL）；人在官方页点到目标后把地址栏 folder_id 贴回 / 导入 | 低；无登录自动化 | 第一周必做 |
| **Playwright 自动化** | 无头/有头浏览器打开 `ShareDeepURL`，输提取码，按段点击文件夹，从 URL 或 DOM 取 folder_id | 验证码、登录墙、频率封禁、页面改版 | 第二阶段；须可一键关掉 |

**明确不做：** 依赖阿里云开放平台 / refresh_token 列目录。若未来官方提供稳定公开接口再评估；当前设计以网页路径 + 半自动为准。

## 6. 任务状态机

本地队列表（见 `schema.md`）每条任务：

```text
pending
  → running
      → ok                 # 已写 deep_links
      → needs_review       # 歧义 / 置信度低 / 需人确认
      → not_found          # 路径段对不上
      → share_invalid      # 分享失效 / 404 / 「分享不存在」
      → captcha_blocked    # 验证码 / 风控页
      → auth_required      # 要登录会话才能看（记录后停该 share 批次）
      → error              # 其它异常（可重试）
      → skipped            # RelPath 空且已有 root；或已有深链且未到期
  ← rate_limited / error（指数退避后重回 pending）
```

**写 `deep_links` 规则：**

- 仅 `ok`（及人工复核通过的 `needs_review`）调用等价 `SetDeepLink(path, folder_id)`。
- `not_found` / `share_invalid` **不**写入错误 folder_id；可选在本地队列保留原因，便于报表。
- 人工清除：folder_id 空 → DELETE（与 pianmu 一致）。

**失败记法（队列字段建议）：** `status`, `error_code`, `error_detail`（短文本，勿存整页 HTML）, `attempts`, `next_run_at`, `last_folder_id`（若走到一半）。

## 7. 限速 / 失败重试

| 项 | 建议默认 |
|---|---|
| 全局并发 | 1（同一浏览器上下文）；多 share 可串行 |
| 同 share 内请求间隔 | 2–5 s 随机抖动 |
| 新开分享页冷却 | 10–30 s |
| 验证码 / 风控 | 该 share 暂停 6–24 h；任务 `captcha_blocked` |
| `error` 重试 | 最多 3 次；退避 1m → 5m → 30m |
| `not_found` / `share_invalid` | 默认不自动重试；TTL 到期后整波复验 |
| 日配额（可选） | 如 200–500 条成功写入 / 天，可配置 |

定时策略：

- **常驻 worker（推荐开发期）**：本机 `go run` / Windows 服务，从队列取 `pending` 且 `next_run_at <= now`。
- **cron 切片（推荐过夜）**：每晚本地 3 点窗口跑 N 条（与 pianmu 目录刷新错开或同窗但错 30min），跑完退出。
- 勿 24h 满速扫；优先 P0 慢速填满，再扩 P1。

## 8. 人工复核

触发：`ambiguous`、末级像文件但父目录同名多、自动化置信度低、验证码后人工续跑。

产出：

1. Web 小页或 CLI：`path`、`title`、`RelPath`、挂载根打开链接、候选 folder_id（若有）。
2. 人确认后写 `deep_links`，任务 → `ok`。
3. 也可继续用 pianmu 条目页「详情 → 深链 folder_id」人手保存（已有能力）；扫描器导入同一张表即可。

半自动主流程：扫描器**只负责排队 + 打开/记录**，默认不自动 UPSERT，除非配置 `AUTO_COMMIT=1` 且状态为唯一匹配 `ok`。

## 9. 安全与风控

- **凭证**：不读 NAS `aliyunpan_config.json`；不提交 cookie / storage state 进 git。若 Playwright 需登录会话，会话文件放本机私有路径，`.gitignore`。
- **写库面**：最小权限；优先「导出 SQL → 人工 review → 导入」，自动化直写需显式开关。
- **网络**：只访问官方分享域名（`alipan.com` / `aliyundrive.com` 等公开页）；不出站打开放平台。
- **滥用**：限速 + 日配额 + 单 share 熔断；验证码立即停，不破解、不打码平台对接（设计禁止）。
- **隐私**：队列日志不写提取码明文到远程；本地 debug 可掩码（`pwd=****`）。
- **与 pianmu 共存**：短事务写 `deep_links`；检测 `PIANMU_PUBLIC` 无关——扫描器不暴露 HTTP 管理面到公网（若做本地 UI，默认 `127.0.0.1`）。

### 风险与备选（必须写进运维预期）

| 风险 | 影响 | 备选 |
|---|---|---|
| 官方页要登录 / 改版 | 自动化中断 | 半自动清单；pianmu 人手填 |
| 验证码频繁 | 批次停摆 | 降频、换时段、人工 |
| 目录改名 / 分享换盘 | `not_found` / `share_invalid` | TTL 复验；删除旧深链可选策略（默认保留旧值并标 stale） |
| DB 锁 | Web 卡顿 | 快照入队 + 批量小事务写回 |

## 10. 部署形态（概念）

- **开发**：Windows 本机，读本机 `./data/pianmu.db` 或 scp 下来的副本。
- **家宽**：旁路跑在本机或 NAS 旁容器；**不要**打进 `pianmu` compose 服务同一镜像。
- 与 iStoreOS pianmu 通信：挂载 volume 只读/读写 `pianmu.db`，或 API 将来由 pianmu 提供 `POST /deep-link`（已有表单接口，扫描器可模拟内网 POST——可选，非 MVP 必需）。

## 11. 与路径算法的一致性要求

扫描器内必须复刻（或 go module replace 引用）pianmu 的：

- `NormalizePath` / `pathClean`
- `RelPath`
- `ResolveShare` 最长前缀语义
- `ShareDeepURL`（阿里云分支）仅用于生成打开链接，不入库

单测：用 pianmu `store_test.go` 同款样例路径断言 RelPath 与深链拼装一致。

## 12. 成功标准（产品）

- P0 条目中，人工抽检深链打开后目录名与 RelPath 末级一致率 ≥ 95%（歧义已标 needs_review 的不算分母失败）。
- 连续跑 7 天无账号封禁类事故（以「被动停 + 人工」为准，不追求硬刚验证码）。
- pianmu 条目页对有深链条目显示「打开深链」，且 index 刷新后深链仍在。
