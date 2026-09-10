# pianmu-nas（单条转存后用官方 CLI 下载）

独立于 pianmu 的旁路：把**一条**阿里云分享资源转存到自己的资源库独立文件夹，再调用已安装的官方 `aliyunpan` 下载到极空间。

## 边界

- pianmu 只发任务（条目资料），不读 token、不转存、不下载。
- **禁止**官方 `aliyunpan save`（会拷分享根目录）。
- 下载用 Z4Pro 上 [tickstep/aliyunpan](https://github.com/tickstep/aliyunpan) **Release 二进制**（`internal/install` 可自动下载；见 `docs/manage.md`），不维护 `pianmu-aliyunpan` fork。
- 115 / PikPak / 夸克不做。
- 未开通「三方应用权益包」时下载约 1.5MB/s，这是官方限制。

## 流程

1. 按 RelPath（或深链 folder_id）在分享里定位这一条。
2. 在资源库 `/新影视资源库小能储存文件夹/{片名}/` 建独立文件夹。
3. 只 FileCopy 这一个 file_id。
4. `aliyunpan download --saveto <NAS目录> <该文件夹云盘路径>`。

`rel_path` 为空（等于整挂载）则拒绝。

## 运行（Z4Pro）

配置目录沿用现成文件，不要把 token 拷进仓库：

```
ALIYUNPAN_CONFIG_DIR=/tmp/zfsv3/sata11/17817887760/data/docker/aliyunpan-sync
PIANMU_NAS_PAN_DIR=/新影视资源库小能储存文件夹
```

`PIANMU_NAS_BIN` 可选；未设时自动安装到 `{PIANMU_NAS_DATA}/bin/aliyunpan`。管理页：`http://10.0.0.100:8789/settings`（或 `/_nas/settings`）。

二进制与队列：`.../aliyunpan-sync/pianmu-nas/`。`bash serve.sh` 即可。`影视资源` 是 root 所有：普通用户落到 `pianmu-nas/downloads`；`sudo bash serve.sh` 才写入片库。

开机自启（root crontab + 每 5 分钟探活）：在 NAS 上执行一次  
`sudo bash install-autostart.sh`  
（脚本在本目录；会去掉普通用户冲突的 `@reboot`）。

单条转存走 Web API。配置里 `webapiToken.accessToken` 必须非空（官方 `login` 要授权 + 扫码两次）。只有 OpenAPI token 时队列会失败，不会 FileCopy。

面板：`http://10.0.0.100:8789`（或 `/_nas/`）。

## 落盘之后怎么看

本机路径（`sudo` 写入片库时）：

`/tmp/zfsv3/sata11/17817887760/data/影视资源/新影视资源库小能储存文件夹/{片名}/`

CLI `--saveto` 会把云盘子路径接在「影视资源」下面。

**不要**把极空间网页当观看入口。网页有，但日常不用：

- 内网文件：`http://10.0.0.100:5055`
- 公网登录：https://zconnect.cn

观看走现成通道：其它软件挂 **WebDAV**（NAS 上 5005/5006），或 **极空间影视** App 扫「影视资源」。产品上完成后记本机路径即可，不要做「打开 5055 / 生成分享链接」。

SSH：`ssh z4pro`。提权用 `sudo -i`，等用户输入密码。

本机 Go：`C:\Users\wufuh\sdk\go\bin`，`goproxy.cn`。不要 push（无 origin）。
