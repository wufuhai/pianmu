# 验收清单

对照 [`README.md`](README.md) / [`AGENTS.md`](AGENTS.md)。

- [ ] http://10.0.0.200:8787 能开，目录约三十多万条
- [ ] 搜索「霸王别姬」或「流浪地球」有结果
- [ ] 点分类能往下翻，默认阿里云
- [ ] 列表海报先占位，滚到卡片才向豆瓣拉图
- [ ] 条目页海报立即出现；「打开分享」进挂载目录（阿里云 `/folder/`，有码 `?pwd=`）
- [ ] 分享内相对路径可复制
- [ ] pianmu **不会**转存或下载
- [ ] 转存目标仍是「新影视资源库小能储存文件夹」
- [ ] 极空间官方备份仍是落盘主路径

已知限制：无真实体积；到不了单部 `file_id`；115 无 folder 深链；海报靠豆瓣 URL。

```bash
ssh istoreos "docker ps --filter name=pianmu; docker logs pianmu --tail 80"
```
