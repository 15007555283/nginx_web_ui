# Nginx Web UI

一个轻量的 Nginx 管理面板，使用 Go、Vue 3 和 Naive UI 构建。前端内嵌到单个可执行文件，使用 JSON 文件保存数据，无需额外数据库。

## 功能

- 管理静态站点和 302 跳转站点
- 上传 ZIP 部署静态网页
- Cloudflare 域名解析同步与 SSL 设置
- Nginx 配置检测、重载和重启
- 用户管理与操作日志

创建「302 跳转」时，来源填 `www.aaa.com/1002`，目标填 `https://kkk.hhh.com`，勾选「保留查询参数」。访问 `/1002?1=2&bbb=ccc` 会跳到 `https://kkk.hhh.com?1=2&bbb=ccc`。目标已有参数时，来源参数追加在其后。新建跳转默认勾选，已有跳转可在编辑时开启。

跳转目标支持编码后最多 16 KiB。可以直接粘贴查询参数带 `{{campaign.name}}` 等占位符的推广链接，保存时会对大括号做 URL 编码，保留原有参数顺序和嵌套链接的编码。

## 构建与运行

准备 Go、Node.js 和 npm，在项目根目录执行：

```bash
make build
cp config.example.json config.json
```

按实际环境修改 `config.json` 中的监听端口、存储目录和 Nginx 配置，然后启动：

```bash
./nginx_web_ui --config ./config.json
```

默认访问 `http://127.0.0.1:8080`，首次打开时创建账户。

本地体验可设置 `"local_mode": true`，无需安装 Nginx；同时保持 `cloudflare.enabled` 为 `false`，避免修改真实域名解析。

部署时只需可执行文件和配置文件，数据目录会在运行时创建。配置示例见 [config.example.json](config.example.json)。
