# GV 接码终端 (gv-mail-backend)

Google Voice 短信转发到 Gmail 后，在 VPS 上通过 IMAP 读取最近 24 小时验证码并在网页显示。
支持多邮箱多号码添加。
- 测试站：https://gvmail.ddns.tn/
## 一键在线安装（VPS 上运行）

```bash
curl -fsSL https://raw.githubusercontent.com/psen888/gv-mail-backend/main/install-online.sh | bash
```

- 脚本会自动下载最新 Release 二进制（支持 amd64/arm64）并进入安装流程。
- 邮箱：根据提示填写相关 Gmail 和应用专用密码。
- 协议：一般默认imap。
- 端口：自定义后端端口。
- 部署方式：一般选择默认1方式Cloudflare直连。如果是使用其他端口请记得添加端口回源。
- 域名：填写你指向当前VPS IP的域名。
- 号码：可输入所有邮箱下的GV号码，也可只添加其中任意号码。

## 更新

重新运行上面的一键命令即可，已有端口、部署方式和号码会保留。

## 卸载

```bash
systemctl stop gv-mail-backend
systemctl disable gv-mail-backend
rm -f /etc/systemd/system/gv-mail-backend.service
systemctl daemon-reload
rm -rf /opt/gv-mail-backend
```

服务、二进制和配置（包括邮箱和应用专用密码）都会删掉。

如果用了 Nginx 反代，再删站点配置：

```bash
rm -f /etc/nginx/sites-enabled/gv-mail-backend /etc/nginx/sites-available/gv-mail-backend
nginx -t && systemctl reload nginx
```

Cloudflare 的 DNS 记录和回源规则需在 Cloudflare 后台手动删除。


## 手动修改配置

安装信息保存在 VPS 的 `/opt/gv-mail-backend/.env`（权限 600）：`GMAIL_ACCOUNTS`（多邮箱，格式 `邮箱1:应用密码1;邮箱2:应用密码2`）、`GV_NUMBERS`、`PORT`、`LISTEN`、`MAIL_PROTOCOL`。
改完重启：`systemctl restart gv-mail-backend`。

## 说明

- 只显示 Google Voice 转发到邮箱的短信，不会显示邮箱自己收到的验证码。
- Gmail 需要开启两步验证并生成应用专用密码，专用密码只填在 VPS 上。
- 两步验证开启：https://myaccount.google.com/signinoptions/twosv?
- 应用专用密码：https://myaccount.google.com/apppasswords
