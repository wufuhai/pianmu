# NAS 旁路：外部 CLI + 管理面

## 原则

- **不维护** `pianmu-aliyunpan` fork；运行时用 [tickstep/aliyunpan](https://github.com/tickstep/aliyunpan) **Release 二进制**。
- 片目 `pianmu` 仍不读 token、不下载；只代理 `POST /admin/nas-fetch`。
- 配置与登录在 **Z4Pro 上的 `services/nas`**（`/_nas/` 反代）完成。

## P0（已实现）

| 功能 | 说明 |
|---|---|
| 自动安装 CLI | 启动时或 `POST /api/install-cli` 从 GitHub Release 下载到 `{PIANMU_NAS_DATA}/bin/` |
| `settings.json` | `config_dir`、`bin`、`pan_dir`、`pan_folder_id`、`save_dir` |
| 管理页 | `GET /settings` 改路径；首页展示 CLI / 登录状态 |
| 状态 API | `GET /api/status`（内网） |

环境变量仍优先于 `settings.json`（兼容 `serve.sh`）。

## P1（待做）

- Web 二维码登录（官方 `login` 双重扫码）
- `pan_folder_id` 参与转存定位

## P2（待做）

- 片目 `/admin` 嵌 NAS 状态摘要

## 不做

- CLI 源码进 monorepo
- pianmu 读 NAS config / token
- 官方 `aliyunpan save` 整库转存
