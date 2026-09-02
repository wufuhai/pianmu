# pianmu-deeplink（深链扫描器）

独立于 [pianmu](https://github.com/wufuhai/pianmu) 的旁路工具：按社区目录相对路径，在官方分享页（或等价手段）核对并解析深层 `folder_id`，写回 pianmu 本地库。

## 与 pianmu 的关系

pianmu 是局域网影视目录**薄层**：

- 拉社区 index/update、搜索、浏览、给出官方分享。
- **不转存、不下载、不读阿里云 token**，不做网盘客户端。
- 分享只能开到挂载根 `root_folder_id`；索引行没有单部 `file_id`。
- 已支持本地表 `deep_links(path → folder_id)`：人手可填；有深链时条目页优先「打开深链」。
- 本项目负责**定时/批量扫描**填 `deep_links`，不要把 Chromium 塞进 pianmu Docker。

pianmu 部署：`http://10.0.0.200:8787`（iStoreOS）；本机 `127.0.0.1:8787`。  
SQLite：`PIANMU_DATA` / 默认 `./data/pianmu.db`；线上容器内 `/data/pianmu.db`。

深链写入约定（与 pianmu 一致）：

- 路径键：与 `store.NormalizePath` 相同（`/` 开头、去 `./`）。
- `folder_id`：阿里云盘地址 `/folder/{id}` 中的 id；空则删除覆盖。
- 表不随 index 全量替换清掉。

## 明确不做

- 不改 pianmu 产品边界；不 fork 小雅；不接已废 Open API / 流传 client_id。
- 不在 pianmu 进程内嵌浏览器自动化。
- 115 / PikPak / 夸克可先只支持阿里云（`source=aliyun` / AliyundriveShare）。

## 家宽对照（只读背景）

| 机器 | 用途 |
|---|---|
| iStoreOS 10.0.0.200 | pianmu Docker :8787 |
| 本机 Windows | 开发；Go 在 `C:\Users\wufuh\sdk\go\bin` |

## 本仓库目标

设计并实现「扫深链」：读 pianmu DB（或导出任务队列）→ 按 `RelPath` 在分享内定位 → 得到 `folder_id` → `SetDeepLink` / 写库。  
优先：**可人工复核、可断点续跑、可限速**；自动化手段与风控策略在设计里单独评估。

设计文档：[`docs/design.md`](docs/design.md)、[`docs/mvp.md`](docs/mvp.md)、[`docs/schema.md`](docs/schema.md)。
