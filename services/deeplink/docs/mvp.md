# MVP：第一周最小可行范围

只做**阿里云分享**深链补全；默认**半自动**；能断点、能限速、能写回 `deep_links`。

## 1. 范围（做）

| 项 | 说明 |
|---|---|
| 输入 | 直接读 `pianmu.db`：`items` + `shares` + 已有 `deep_links` |
| 过滤 | `source = 'aliyun'`（或 path/driver 判定为阿里云）；`shares.driver` 含 `Aliyundrive` / 默认阿里云分支 |
| 优先级 | **P0**：评分 ≥ 8.0、有海报、已匹配分享、尚无深链（对齐首页推荐） |
| 路径 | 复刻 `NormalizePath` / `ResolveShare` / `RelPath`；文件后缀末段剥掉 |
| 定位 | RelPath 为空 → 可用 `root_folder_id` 直接作为深链或 skip；非空 → 按目录段解析 |
| 自动化深度 | **半自动为主**：产出待确认清单（CSV/本地页）；可选「唯一匹配才 AUTO_COMMIT」 |
| Playwright | **可选探针**：仅验证「打开分享 + 读当前 URL folder_id」；不做全库无人值守强扫 |
| 写库 | 仅 `deep_links`；或导出 `INSERT` SQL 人工导入 |
| 队列 | 本地 SQLite（见 `schema.md`），状态机最小集：`pending/running/ok/needs_review/not_found/share_invalid/error/skipped` |
| 限速 | 并发 1；间隔 ≥ 2s；日成功上限可配置（默认 200） |
| 运行 | 本机 CLI：`enqueue` → `run` / `export-review` → `commit`；可夜间 cron 跑一小批 |

## 2. 范围（不做）

- 115 / PikPak / 夸克
- 读阿里云 token / Open API
- 打码、绕过验证码
- 塞进 pianmu Docker / 改 pianmu 业务代码（人手填 UI 已存在则不动）
- 全量历史目录一夜扫完
- 公网暴露扫描器管理口

## 3. 一周切片（建议日程）

| 天 | 交付 |
|---|---|
| D1 | 仓库骨架：读 DB、NormalizePath/RelPath/ResolveShare 单测对齐 pianmu；入队 P0 SQL |
| D2 | 本地队列表 + CLI `enqueue` / `status`；RelPath 空直写/跳过逻辑 |
| D3 | 半自动导出：CSV 含 path、title、rel_path、share 打开 URL、提取码掩码提示 |
| D4 | `commit`：从 CSV/stdin 读 `path,folder_id` → UPSERT `deep_links`；与 pianmu 条目页互验 |
| D5 | 失败状态与重试字段；简单限速；`not_found`/`share_invalid` 不写脏数据 |
| D6 | （可选）Playwright 探针：打开一个已知分享，按 1–2 层目录取 folder_id；失败则文档标「仅半自动」 |
| D7 | 验收清单跑通 + 文档收尾；本机对 P0 至少提交 20 条经人工确认的深链 |

## 4. 验收清单

### 4.1 功能

- [ ] 从真实或夹具 `pianmu.db` 入队，仅阿里云 P0，排除已有 `deep_links`
- [ ] `NormalizePath("./电影/中国/活着")` → `/电影/中国/活着`（与 pianmu 一致）
- [ ] 最长前缀挂载后 `RelPath` 与 pianmu `ResolveShare` 一致
- [ ] RelPath 末段为 `.mkv` 等时只解析到父目录
- [ ] RelPath 为空时行为符合文档（写 root 或 skipped）
- [ ] `commit` 后 pianmu `GetDeepLink` / 条目页显示「打开深链」
- [ ] index 全量替换后 `deep_links` 行仍在
- [ ] 错误状态不写入虚假 `folder_id`
- [ ] `folder_id` 空提交会删除该 path 深链（与 `SetDeepLink` 语义一致）

### 4.2 安全 / 边界

- [ ] 仓库与日志无 refresh_token、无完整 cookie 提交
- [ ] 未配置时不自动 Playwright 狂扫
- [ ] 写库开关明确（直写 vs 仅导出）
- [ ] 验证码类失败会暂停该 share，而非死循环

### 4.3 体验抽检

- [ ] 任取 5 条已 commit 深链，浏览器打开后目录与 RelPath 末级目录名一致
- [ ] 有提取码分享：清单提示先复制码（与 pianmu 行为一致即可）
- [ ] 「没有匹配到分享挂载」的条目不会入 P0 队（或入队即 skipped）

### 4.4 运维

- [ ] `status` 能看出 pending/ok/失败分布
- [ ] 中断后再次 `run` 不重复成功写脏；ok 任务默认跳过
- [ ] PowerShell 脚本无 `&&` 依赖（文档命令符合 Windows）

## 5. MVP 成功定义

一周内：半自动链路跑通，P0 至少 **20** 条人工确认深链进库，pianmu 条目页可「打开深链」；自动化若不稳定则保留探针代码但默认关闭，不阻塞 MVP 合格。

## 6. 下一步（MVP 之后，勿提前做大）

- 常驻 worker + 夜间配额
- Playwright 多层目录稳健化（仍旁路）
- `needs_review` 本地小 UI
- TTL 复验与 stale 策略
- 按分类队列调度
- （远）若 pianmu 提供稳定内网 API，改为 API 写深链避免直连 DB
