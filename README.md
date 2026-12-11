# GV 接码终端 (gv-mail-backend)

Google Voice 短信转发到 Gmail 后，在 VPS 上通过 IMAP 读取最近 24 小时验证码并在网页显示。自用工具，无需 Python，单二进制运行。

## 一键在线安装（VPS 上运行）

```bash
curl -fsSL https://raw.githubusercontent.com/psen888/gv-mail-backend/main/install-online.sh | REPO=psen888/gv-mail-backend bash
```

脚本会自动下载最新 Release 二进制（支持 amd64/arm64）并进入安装流程：自定义端口、选择 Cloudflare 直连或 Nginx 反代（自动装 Nginx + certbot 配 HTTPS）、手动输入号码1..号码N、填 Gmail 和应用专用密码。

## 更新

重新运行上面的一键命令即可，已有端口、部署方式和号码会保留。

## 配置

安装信息保存在 VPS 的 `/opt/gv-mail-backend/.env`（权限 600）：`GMAIL_USER`、`GMAIL_APP_PASSWORD`、`GV_NUMBERS`、`PORT`、`LISTEN`、`MAIL_PROTOCOL`。
改完重启：`systemctl restart gv-mail-backend`。

## 说明

- 只显示 Google Voice 转发到邮箱的短信，不会显示邮箱自己收到的验证码。
- Gmail 需要开启两步验证并生成应用专用密码，专用密码只填在 VPS 上。
- 两步验证开启：https://myaccount.google.com/signinoptions/twosv?
- 应用专业密码：https://myaccount.google.com/apppasswords
