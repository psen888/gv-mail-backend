#!/usr/bin/env bash
# Debian/Ubuntu 一键安装：IMAP/POP3 版接码后端（systemd 服务）
# 重跑安装会保留已有的 PORT/LISTEN，不会冲掉 Cloudflare 直连的 0.0.0.0:80
set -euo pipefail
cd "$(dirname "$0")"
[ "$(id -u)" = 0 ] || { echo "请用 root 或 sudo 运行"; exit 1; }

# 读取已有配置，更新时全部回车保留，不用重新输入
OLD_DOMAIN=""; OLD_GMAIL_USER=""; OLD_APP_PASSWORD=""; OLD_ACCOUNTS=""; OLD_PROTOCOL=""; OLD_PORT=""; OLD_LISTEN=""
if [ -f /opt/gv-mail-backend/.env ]; then
  OLD_DOMAIN="$(grep -E '^DOMAIN=' /opt/gv-mail-backend/.env | tail -1 | cut -d= -f2- || true)"
  OLD_GMAIL_USER="$(grep -E '^GMAIL_USER=' /opt/gv-mail-backend/.env | tail -1 | cut -d= -f2- || true)"
  OLD_APP_PASSWORD="$(grep -E '^GMAIL_APP_PASSWORD=' /opt/gv-mail-backend/.env | tail -1 | cut -d= -f2- || true)"
  OLD_ACCOUNTS="$(grep -E '^GMAIL_ACCOUNTS=' /opt/gv-mail-backend/.env | tail -1 | cut -d= -f2- || true)"
  OLD_PROTOCOL="$(grep -E '^MAIL_PROTOCOL=' /opt/gv-mail-backend/.env | tail -1 | cut -d= -f2 || true)"
  OLD_PORT="$(grep -E '^PORT=' /opt/gv-mail-backend/.env | tail -1 | cut -d= -f2 || true)"
  OLD_LISTEN="$(grep -E '^LISTEN=' /opt/gv-mail-backend/.env | tail -1 | cut -d= -f2 || true)"
  [ -n "$OLD_GMAIL_USER" ] && echo "检测到已有配置，更新时直接回车保留"
fi
GMAIL_ACCOUNTS=""
if [ -n "$OLD_ACCOUNTS" ]; then
  read -rp "已有邮箱配置，直接回车保留，输入 r 重新输入: " KEEP_ACC
  [ "$KEEP_ACC" = "r" ] || GMAIL_ACCOUNTS="$OLD_ACCOUNTS"
elif [ -n "$OLD_GMAIL_USER" ]; then
  read -rp "已有邮箱 $OLD_GMAIL_USER，直接回车保留并可继续添加，输入 r 重新输入: " KEEP_ACC
  if [ "$KEEP_ACC" != "r" ]; then
    GMAIL_ACCOUNTS="$OLD_GMAIL_USER:$OLD_APP_PASSWORD"
  fi
fi
if [ -z "$GMAIL_ACCOUNTS" ] || [ -n "$OLD_GMAIL_USER" ]; then
  echo "依次添加邮箱（收 GV 转发短信的 Gmail），输完在邮箱处直接回车结束："
  i=1
  while true; do
    read -rp "邮箱$i: " ACC_USER
    [ -n "$ACC_USER" ] || break
    read -rsp "邮箱$i 应用专用密码（16 位，输入不显示）: " ACC_PASS; echo
    [ -n "$ACC_PASS" ] || { echo "应用专用密码不能为空"; continue; }
    GMAIL_ACCOUNTS="${GMAIL_ACCOUNTS:+$GMAIL_ACCOUNTS;}$ACC_USER:$ACC_PASS"
    i=$((i+1))
  done
fi
[ -n "$GMAIL_ACCOUNTS" ] || { echo "至少添加一个邮箱"; exit 1; }
GMAIL_USER="${GMAIL_ACCOUNTS%%:*}"
GMAIL_APP_PASSWORD="${GMAIL_ACCOUNTS#*:}"; GMAIL_APP_PASSWORD="${GMAIL_APP_PASSWORD%%;*}"
read -rp "协议 imap 或 pop3 [${OLD_PROTOCOL:-imap}]: " MAIL_PROTOCOL; MAIL_PROTOCOL="${MAIL_PROTOCOL:-${OLD_PROTOCOL:-imap}}"
case "$MAIL_PROTOCOL" in imap|pop3) ;; *) echo "协议只能是 imap 或 pop3"; exit 1;; esac


# 自定义端口 + 选择部署方式；重跑安装默认保留已有端口/方式，可直接回车
DEFAULT_PORT="${OLD_PORT:-8080}"
DEFAULT_MODE=1
[ "$OLD_LISTEN" = "127.0.0.1" ] && DEFAULT_MODE=2
while true; do
  read -rp "自定义后端端口 [$DEFAULT_PORT]: " PORT
  PORT="${PORT:-$DEFAULT_PORT}"
  if echo "$PORT" | grep -Eq '^[0-9]+$' && [ "$PORT" -ge 1 ] && [ "$PORT" -le 65535 ]; then
    break
  fi
  echo "端口不对，应为 1-65535 的数字，重新输入"
done
read -rp "部署方式 1=Cloudflare直连(0.0.0.0:$PORT) 2=Nginx反代(自动装Nginx并配反代到127.0.0.1:$PORT) [$DEFAULT_MODE]: " MODE
MODE="${MODE:-$DEFAULT_MODE}"
case "$MODE" in
  1) LISTEN=0.0.0.0 ;;
  2) LISTEN=127.0.0.1 ;;
  *) echo "只能选 1 或 2"; exit 1 ;;
esac
echo "后端监听：$LISTEN:$PORT（部署方式 $MODE）"
if [ "$MODE" = "2" ]; then
  read -rp "域名${OLD_DOMAIN:+ [$OLD_DOMAIN]}: " DOMAIN; DOMAIN="${DOMAIN:-$OLD_DOMAIN}"
  [ -n "$DOMAIN" ] || { echo "Nginx 反代需要域名"; exit 1; }
else
  read -rp "域名（Cloudflare 直连可回车跳过）${OLD_DOMAIN:+ [$OLD_DOMAIN]}: " DOMAIN; DOMAIN="${DOMAIN:-$OLD_DOMAIN}"
fi

# 手动输入 GV 号码（号码1..号码N），已有配置可直接回车保留
OLD_NUMBERS=""
if [ -f /opt/gv-mail-backend/.env ]; then
  OLD_NUMBERS="$(grep -E '^GV_NUMBERS=' /opt/gv-mail-backend/.env | tail -1 | cut -d= -f2- || true)"
fi
GV_NUMBERS=""
if [ -n "$OLD_NUMBERS" ]; then
  read -rp "已有号码 $OLD_NUMBERS，直接回车保留，输入 r 重新输入: " KEEP
  [ "$KEEP" = "r" ] || GV_NUMBERS="$OLD_NUMBERS"
fi
if [ -z "$GV_NUMBERS" ]; then
  echo "依次输入 GV 号码（10 位数字，可带 +1），输完直接回车结束："
  i=1
  while true; do
    read -rp "号码$i: " NUM
    [ -n "$NUM" ] || break
    NUM="$(echo "$NUM" | tr -cd '0-9')"
    [ ${#NUM} -eq 11 ] && NUM="${NUM#1}"
    if [ ${#NUM} -ne 10 ]; then echo "号码不对，应为 10 位数字，重新输入"; continue; fi
    GV_NUMBERS="${GV_NUMBERS:+$GV_NUMBERS,}$NUM"
    i=$((i+1))
  done
  [ -n "$GV_NUMBERS" ] || { echo "至少输入一个号码"; exit 1; }
fi
echo "号码列表：$GV_NUMBERS"

install -d -m 0755 /opt/gv-mail-backend
install -m 0755 gv-mail-backend /opt/gv-mail-backend/gv-mail-backend
cat > /opt/gv-mail-backend/.env <<ENV
PORT=$PORT
LISTEN=$LISTEN
MAIL_PROTOCOL=$MAIL_PROTOCOL
GMAIL_USER=$GMAIL_USER
GMAIL_APP_PASSWORD=$GMAIL_APP_PASSWORD
IMAP_HOST=imap.gmail.com:993
POP_HOST=pop.gmail.com:995
MAX_FETCH=50
GV_NUMBERS=$GV_NUMBERS
GMAIL_ACCOUNTS=$GMAIL_ACCOUNTS
DOMAIN=$DOMAIN
ENV
chmod 600 /opt/gv-mail-backend/.env
install -m 0644 gv-mail-backend.service /etc/systemd/system/gv-mail-backend.service
systemctl daemon-reload
systemctl enable gv-mail-backend
systemctl restart gv-mail-backend
sleep 1
curl -fsS http://127.0.0.1:$PORT/healthz && echo
# 选择 Nginx 反代时：自动安装 Nginx 并配置反代到后端
if [ "$MODE" = "2" ]; then
  echo "正在安装 Nginx 和 certbot..."
  export DEBIAN_FRONTEND=noninteractive
  apt-get update -y
  apt-get install -y nginx certbot python3-certbot-nginx
  cat > /etc/nginx/sites-available/gv-mail-backend <<NGINX
server {
    listen 80;
    listen [::]:80;
    server_name $DOMAIN;

    location / {
        proxy_pass http://127.0.0.1:$PORT;
        proxy_http_version 1.1;
        proxy_set_header Host \$host;
        proxy_set_header X-Real-IP \$remote_addr;
        proxy_set_header X-Forwarded-For \$proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto \$scheme;
    }
}
NGINX
  ln -sf /etc/nginx/sites-available/gv-mail-backend /etc/nginx/sites-enabled/gv-mail-backend
  rm -f /etc/nginx/sites-enabled/default
  nginx -t
  systemctl enable nginx >/dev/null 2>&1 || true
  systemctl restart nginx 2>/dev/null || systemctl reload nginx 2>/dev/null || nginx -s reload 2>/dev/null || nginx
  echo "Nginx 反代已配置：$DOMAIN -> 127.0.0.1:$PORT"
  read -rp "是否用 certbot 自动配 HTTPS？域名需已解析到本机 [Y/n]: " USE_HTTPS
  if [ "${USE_HTTPS:-Y}" != "n" ] && [ "${USE_HTTPS:-Y}" != "N" ]; then
    if certbot --nginx -d "$DOMAIN" --redirect --non-interactive --agree-tos --register-unsafely-without-email; then
      echo "HTTPS 已配置：https://$DOMAIN"
    else
      echo "certbot 失败（多半是域名还没解析到本机），先用 http://$DOMAIN，解析生效后手动运行：certbot --nginx -d $DOMAIN --redirect"
    fi
  fi
fi

CF_NOTE=""
if [ "$MODE" = "1" ] && [ "$PORT" != "80" ]; then
  CF_NOTE="注意：Cloudflare 直连端口不是 80，需要在 Cloudflare 规则里加 Origin Rule，把回源端口改写为 $PORT；或者把端口改回 80 就不用。"
fi
cat <<TIP

后端已启动（$LISTEN:$PORT，协议 $MAIL_PROTOCOL）。
Cloudflare 直连：DNS 橙云指向本机、SSL/TLS 选 Flexible，打开 https://$DOMAIN 即可。$CF_NOTE
Nginx 反代：已自动安装并配置好，打开 https://$DOMAIN（没配 HTTPS 时用 http://$DOMAIN）。
无网站密码，域名不要外传。
TIP
