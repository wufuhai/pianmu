# Schema 草案

两层存储可并存：

1. **pianmu.db → `deep_links`**：唯一对产品生效的结果表（pianmu 已实现）。
2. **扫描器本地库 → 队列 / 缓存**：任务状态、失败原因、目录缓存；**不要**把队列塞进 pianmu 业务库（除非日后显式迁移）。

## 1. pianmu：`deep_links`（只写这一张结果表）

与 pianmu `migrateDeepLinks` 一致，扫描器不得改表结构除非与 pianmu 同步发版：

```sql
CREATE TABLE IF NOT EXISTS deep_links (
  path TEXT PRIMARY KEY,          -- NormalizePath 后的条目路径
  folder_id TEXT NOT NULL,        -- 阿里云 /folder/{id}
  updated_at TEXT NOT NULL        -- 本地时间 '2006-01-02 15:04:05'
);
```

写入语义对齐 `SetDeepLink`：

- `folder_id` 空或 `root` → `DELETE FROM deep_links WHERE path = ?`
- 否则 `INSERT ... ON CONFLICT(path) DO UPDATE`

扫描器**禁止**修改 `items` / `shares` / `meta` / excludes。

## 2. 本地库：建议路径

`PIANMU_DEEPLINK_DATA` 默认 `./data/deeplink.db`（与 pianmu `./data` 分开，避免误伤）。

### 2.1 `scan_jobs` 任务队列

```sql
CREATE TABLE IF NOT EXISTS scan_jobs (
  id            INTEGER PRIMARY KEY,
  path          TEXT NOT NULL UNIQUE,   -- NormalizePath(item.path)
  item_id       INTEGER,                -- 可选，来自 items.id
  title         TEXT,
  source        TEXT,                   -- 期望 aliyun
  mount_path    TEXT,
  driver        TEXT,
  share_id      TEXT,
  share_pwd     TEXT,                   -- 本地可存；导出日志须掩码
  root_folder_id TEXT,
  rel_path      TEXT,                   -- RelPath；文件名已剥离后的目录相对路径
  priority      INTEGER NOT NULL DEFAULT 100,  -- 越小越优先；P0=10
  status        TEXT NOT NULL DEFAULT 'pending',
  -- pending|running|ok|needs_review|not_found|share_invalid|
  -- captcha_blocked|auth_required|error|skipped|rate_limited
  folder_id     TEXT,                   -- 解析结果（确认前可空）
  confidence    REAL,                   -- 0~1，可选
  error_code    TEXT,
  error_detail  TEXT,
  attempts      INTEGER NOT NULL DEFAULT 0,
  next_run_at   TEXT,                   -- ISO8601 或 pianmu 同款本地时间戳
  locked_at     TEXT,
  created_at    TEXT NOT NULL,
  updated_at    TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_scan_jobs_status_prio
  ON scan_jobs(status, priority, next_run_at);
CREATE INDEX IF NOT EXISTS idx_scan_jobs_share
  ON scan_jobs(share_id, status);
```

### 2.2 `dir_cache` 目录列表缓存（可选，加速同挂载多条目）

同一 `share_id` + `parent_folder_id` 下列出的子文件夹名 → id，避免重复打开同一层。

```sql
CREATE TABLE IF NOT EXISTS dir_cache (
  share_id          TEXT NOT NULL,
  parent_folder_id  TEXT NOT NULL,      -- '' 表示分享根
  name              TEXT NOT NULL,      -- 子文件夹显示名
  folder_id         TEXT NOT NULL,
  fetched_at        TEXT NOT NULL,
  PRIMARY KEY (share_id, parent_folder_id, name)
);

CREATE INDEX IF NOT EXISTS idx_dir_cache_parent
  ON dir_cache(share_id, parent_folder_id);
```

TTL 建议 7–30 天；分享 `share_invalid` 时按 `share_id` 删缓存。

### 2.3 `scan_meta` 扫描器自身配置

```sql
CREATE TABLE IF NOT EXISTS scan_meta (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
-- 例：last_enqueue_at, daily_ok_count, daily_ok_date, auto_commit
```

## 3. 直写 vs 导出（二选一或并存）

| 模式 | 做法 | 适用 |
|---|---|---|
| **A. 直写 pianmu.db** | 任务 `ok` 后短事务 UPSERT `deep_links` | 本机可信、同一 DB 文件 |
| **B. 仅本地队列 + 导出** | `EXPORT` → `deep_links.sql` / CSV；人手或脚本导入 pianmu | 线上 DB、要审核 |
| **A+B** | 直写开发库；生产默认 B | 推荐 |

导出 CSV 列建议：

```text
path,folder_id,share_id,rel_path,title,status,updated_at
```

导入 SQL 示例：

```sql
INSERT INTO deep_links(path, folder_id, updated_at) VALUES
  ('/电影/中国/活着', 'xxxx', '2026-08-30 15:00:00')
ON CONFLICT(path) DO UPDATE SET
  folder_id = excluded.folder_id,
  updated_at = excluded.updated_at;
```

## 4. 入队 SQL 草图（P0，读 pianmu）

逻辑示意（具体列名以实库为准；需在应用层做 ResolveShare，因最长前缀不宜纯 SQL 完美表达）：

```sql
-- 候选：阿里云、高分、有海报、尚无深链
SELECT i.id, i.path, i.title, i.rating, i.poster, i.source
FROM items i
LEFT JOIN deep_links d ON d.path = i.path   -- 注意：items.path 可能未 Normalize；入队前必须 Normalize 再比
WHERE i.source = 'aliyun'
  AND i.poster IS NOT NULL AND i.poster != ''
  AND CAST(i.rating AS REAL) >= 8.0
  AND d.path IS NULL
ORDER BY CAST(i.rating AS REAL) DESC
LIMIT 500;
```

应用层：对每行 `NormalizePath` → `ResolveShare` → 无分享则 `skipped`；有则插入 `scan_jobs`。

**不要**用未规范化的 `items.path` 直接当 `deep_links.path` 主键。

## 5. 状态与写回伪代码

```text
on job success(folder_id):
  if auto_commit:
    BEGIN;
      UPSERT pianmu.deep_links(path, folder_id, now);
      UPDATE scan_jobs SET status='ok', folder_id=?, ...;
    COMMIT;  -- 两库则先写结果再标 ok，失败可重放
  else:
    UPDATE scan_jobs SET status='needs_review', folder_id=?;

on not_found / share_invalid:
  UPDATE scan_jobs SET status=..., error_*;
  -- 不写 deep_links
```

## 6. 迁移原则

- 本地 `deeplink.db` 版本用简单 `schema_version` 整数即可。
- 变更 `deep_links` 表结构必须改 pianmu 并联合发版；本仓库 MVP **不** ALTER pianmu 表。
