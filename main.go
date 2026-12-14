// gv-mail-backend：通过 Gmail IMAP/POP3 读取 Google Voice 转发邮件里的验证码。
// 单个 Go 二进制，无第三方依赖，无需 Python/Node。默认 IMAP，可切换 POP3。
package main

import (
	_ "embed"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
)

var (
	port         = env("PORT", "8080")
	listenAddr   = env("LISTEN", "127.0.0.1")                    // 不用反代时改 0.0.0.0
	mailProtocol = strings.ToLower(env("MAIL_PROTOCOL", "imap")) // imap 或 pop3
	gmailUser    = os.Getenv("GMAIL_USER")
	appPassword  = strings.ReplaceAll(os.Getenv("GMAIL_APP_PASSWORD"), " ", "")
	mailboxes    = parseMailboxes()
	imapHost     = env("IMAP_HOST", "imap.gmail.com:993")
	popHost      = env("POP_HOST", "pop.gmail.com:995")
	maxFetch     = envInt("MAX_FETCH", 50)
)

type mailbox struct{ user, pass string }

// parseMailboxes 解析多邮箱：GMAIL_ACCOUNTS="邮箱1:应用密码1;邮箱2:应用密码2"
// 未设置时回退到单邮箱 GMAIL_USER / GMAIL_APP_PASSWORD。
func parseMailboxes() []mailbox {
	var out []mailbox
	for _, part := range strings.Split(os.Getenv("GMAIL_ACCOUNTS"), ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		u, pw, ok := strings.Cut(part, ":")
		u = strings.TrimSpace(u)
		pw = strings.ReplaceAll(strings.TrimSpace(pw), " ", "")
		if ok && u != "" && pw != "" {
			out = append(out, mailbox{u, pw})
		}
	}
	if len(out) == 0 && gmailUser != "" && appPassword != "" {
		out = append(out, mailbox{gmailUser, appPassword})
	}
	return out
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(k)); err == nil && v > 0 {
		return v
	}
	return def
}

type displayMsg struct {
	From    string `json:"-"`
	Subject string `json:"-"`
	Time    string `json:"time"`
	Text    string `json:"text"`
	Code    string `json:"code"`
	Number  string `json:"number"`
}

var keywordRe = regexp.MustCompile(`(?i)验证码|verification|code|otp|pin`)
var tokenRe = regexp.MustCompile(`[A-Za-z0-9]{2,5}-[A-Za-z0-9]{2,5}|[A-Za-z0-9]{4,10}`)
var numRe = regexp.MustCompile(`\b\d{4,8}\b`)

// isCodeToken 判断一个片段像不像验证码：4-10 位（可带一个连字符），
// 必须含数字；纯数字可以，字母+数字混合也可以（大小写字母都行）。
func isCodeToken(t string) bool {
	plain := strings.ReplaceAll(t, "-", "")
	if len(plain) < 4 || len(plain) > 10 {
		return false
	}
	hasDigit, hasLetter := false, false
	for _, c := range plain {
		switch {
		case c >= '0' && c <= '9':
			hasDigit = true
		case (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z'):
			hasLetter = true
		default:
			return false
		}
	}
	if !hasDigit {
		return false
	}
	// 纯字母的英文单词不要；字母+数字混合、或纯数字才算。
	_ = hasLetter
	return true
}

var urlRe = regexp.MustCompile(`<?https?://[^>\s]+>?`)

func stripNoise(text string) string {
	// 去掉链接（里面常有 topic=1234567 这类数字）
	text = urlRe.ReplaceAllString(text, " ")
	// 去掉 Google Voice 转发邮件页脚（账号/帮助/地址/邮编都在这里）
	for _, marker := range []string{"您的账号", "您收到此电子邮件", "如果您不希望日后再收到", "Google LLC", "1600 Amphitheatre", "如要回复此消息", "要回复此短信"} {
		if i := strings.Index(text, marker); i >= 0 {
			text = text[:i]
		}
	}
	text = regexp.MustCompile(`\n[ \t]*\n[ \t\n]*`).ReplaceAllString(text, "\n")
	return strings.TrimSpace(text)
}

// 自己的 Google Voice 号码列表（纯数字，10 位）
// GV 号码列表：部署时在 .env 里用 GV_NUMBERS 配置（逗号分隔），没配时用下面默认值。
var myNumbers = parseNumbers(os.Getenv("GV_NUMBERS"))

func parseNumbers(raw string) []string {
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\t'
	}) {
		n := normalizeNumber(part)
		if len(n) == 10 && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		return []string{"8888888888"} // 示例号码，部署时在 .env 的 GV_NUMBERS 里改成自己的
	}
	return out
}

var gvFromRe = regexp.MustCompile(`\+?(\d{10,11})[._-]\+?(\d{10,11})[._-][^@\s>]+@txt\.voice\.google\.com`)
var phoneLikeRe = regexp.MustCompile(`\+?\d[\d\s().-]{8,}\d`)

func normalizeNumber(n string) string {
	n = regexp.MustCompile(`\D`).ReplaceAllString(n, "")
	if len(n) == 11 && strings.HasPrefix(n, "1") {
		n = n[1:]
	}
	return n
}

// parseGVNumber 解析收信的 GV 号码：先看 GV 转发地址
// （收信GV号码.发信号码.随机串@txt.voice.google.com，取第一段），
// 再在发件人/主题/全部邮件头/正文里找自己的号码（任意格式）。
func parseGVNumber(from, subject, extra string) string {
	if m := gvFromRe.FindStringSubmatch(from + " " + extra); m != nil {
		if n := normalizeNumber(m[1]); n != "" {
			return n
		}
	}
	hay := from + "\n" + subject + "\n" + extra
	for _, seq := range phoneLikeRe.FindAllString(hay, -1) {
		d := normalizeNumber(seq)
		for _, n := range myNumbers {
			if strings.Contains(d, n) {
				return n
			}
		}
	}
	return ""
}

var subjectSenderRe = regexp.MustCompile(`收到来自\s*\S+\s*的新短信`)

func extractCode(text string) string {
	text = subjectSenderRe.ReplaceAllString(text, " ")
	text = stripNoise(text)
	// 1. 优先找关键词后面紧跟的验证码（数字或大小写字母+数字，如 AbC123、X7K9P2、ABC-123）。
	for _, loc := range keywordRe.FindAllStringIndex(text, -1) {
		end := loc[1] + 40
		if end > len(text) {
			end = len(text)
		}
		for _, tok := range tokenRe.FindAllString(text[loc[1]:end], -1) {
			// 跳过关键词后面常见的英文词（is/your/the 等纯字母已被 isCodeToken 排除，
			// 这里再排除像 code1234 这种把关键词粘连的情况由长度和含数字规则处理）。
			if isCodeToken(tok) {
				return tok
			}
		}
	}
	// 2. 没有关键词时，找独立的大小写字母+数字混合串（至少一个大写或小写字母 + 一个数字，5-10 位）。
	for _, tok := range tokenRe.FindAllString(text, -1) {
		plain := strings.ReplaceAll(tok, "-", "")
		hasDigit, hasUpper, hasLower := false, false, false
		for _, c := range plain {
			switch {
			case c >= '0' && c <= '9':
				hasDigit = true
			case c >= 'A' && c <= 'Z':
				hasUpper = true
			case c >= 'a' && c <= 'z':
				hasLower = true
			}
		}
		if hasDigit && (hasUpper || hasLower) && len(plain) >= 5 && isCodeToken(tok) {
			// 避免把邮箱/域名片段误认：全小写字母+数字且像单词的，置信度低，跳过，
			// 除非它同时含大写。大小写混合或大写+数字优先。
			if hasUpper {
				return tok
			}
		}
	}
	// 3. 最后找纯数字验证码，优先 6 位。
	nums := numRe.FindAllString(text, -1)
	best := ""
	for _, n := range nums {
		if len(n) == 6 {
			return n
		}
		if len(n) > len(best) {
			best = n
		}
	}
	return best
}

//go:embed bg.jpg
var bgJPG []byte

// ---------- handlers ----------
const pageHTML = `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>GV 接码终端</title>
<style>
*{box-sizing:border-box}
body{margin:0;font-family:"Segoe UI",system-ui,sans-serif;color:#1f2937;min-height:100vh;background:linear-gradient(rgba(255,255,255,.55),rgba(255,255,255,.55)),url('/bg.jpg') right center/cover fixed no-repeat #f3f5f8}
.layout{display:flex;max-width:840px;margin:0;min-height:100vh}
aside{width:250px;flex:none;padding:28px 18px;border-right:1px solid rgba(226,232,240,.7);background:rgba(251,252,253,.72);backdrop-filter:blur(10px)}
.logo{font-size:21px;font-weight:800;letter-spacing:2px;color:#111827}
.logo span{color:#2563eb}
.sub{color:#94a3b8;font-size:12px;letter-spacing:3px;margin:6px 0 24px}
.num{display:block;width:100%;text-align:left;padding:14px 16px;margin:10px 0;cursor:pointer;
border:1px solid rgba(226,232,240,.9);border-radius:12px;background:rgba(255,255,255,.82);color:#1f2937;
font-size:16px;font-family:Consolas,monospace;transition:.2s}
.num small{display:block;color:#94a3b8;font-size:12px;letter-spacing:2px;margin-bottom:4px}
.num:hover{border-color:#93c5fd;box-shadow:0 4px 14px rgba(37,99,235,.12)}
.num.active{background:rgba(239,246,255,.92);border-color:#2563eb;color:#1d4ed8;box-shadow:0 4px 14px rgba(37,99,235,.16)}
.num.active small{color:#60a5fa}
main{flex:1;max-width:560px;padding:28px 22px;min-width:0}
.top{display:flex;align-items:center;gap:14px;flex-wrap:wrap}
.refresh{padding:10px 20px;border:1px solid #2563eb;border-radius:10px;cursor:pointer;
background:#2563eb;color:#fff;font-size:14px;letter-spacing:2px;transition:.2s}
.refresh:hover{background:#1d4ed8}
.meta{color:#94a3b8;font-size:13px;word-break:break-all}
.dot{display:inline-block;width:8px;height:8px;border-radius:50%;background:#22c55e;margin-right:6px;animation:pulse 1.6s infinite}
@keyframes pulse{50%{opacity:.35}}
.card{background:rgba(255,255,255,.68);backdrop-filter:blur(10px);border:1px solid rgba(229,234,241,.9);border-radius:14px;padding:18px;margin:14px 0;
box-shadow:0 2px 10px rgba(15,23,42,.05)}
.code{font-size:38px;font-weight:800;letter-spacing:4px;cursor:pointer;color:#111827;font-family:Consolas,monospace}
.code:hover{color:#2563eb}
.text{white-space:pre-wrap;margin-top:10px;line-height:1.6;color:#475569}
@media(max-width:700px){.layout{flex-direction:column}
aside{width:auto;border-right:0;border-bottom:1px solid #e2e8f0;padding:20px 16px}
.num{display:inline-block;width:auto;margin:4px}.num small{display:inline;margin-right:8px}}
</style></head><body><div class="layout">
<aside><div class="logo">GV <span>CODE</span></div><div class="sub">接码终端 · TERMINAL</div><div id="nums"></div></aside>
<main><div class="top"><button class="refresh" onclick="load()">⟳ 刷新</button>
<span class="meta"><span class="dot"></span><span id="status"></span></span></div>
<div id="list"></div></main></div><script>
let NUMBERS=[['','全部号码','ALL NUMBERS']];
let current=''; let loaded=false;
function renderNums(){
  document.getElementById('nums').innerHTML=NUMBERS.map(n=>
   '<button class="num'+(n[0]===current?' active':'')+'" onclick="pick(\''+n[0]+'\')"><small>'+n[1]+'</small>'+n[2]+'</button>').join('');
}
function pick(n){current=n;renderNums();load();}
async function load(){
  if(!loaded)document.getElementById('status').textContent='读取中…';
  const r=await fetch('/api/messages'+(current?'?number='+current:'')); const d=await r.json();
  if(d.error){document.getElementById('status').textContent=d.error;return;}
  loaded=true; document.getElementById('status').textContent=(current?'号码 '+current+' · ':'')+'更新于 '+new Date().toLocaleTimeString();
  const list=document.getElementById('list');
  list.innerHTML=d.messages.map(m=>'<div class="card">'+(m.code?'<div class="code" title="点击复制" onclick="navigator.clipboard.writeText(\''+m.code+'\');this.textContent=\''+m.code+' ✓\'">'+m.code+'</div>':'')+'<div class="text"></div></div>').join('')||'<div class="card">这个号码暂无验证码</div>';
  [...list.querySelectorAll('.card')].forEach((el,i)=>{if(!d.messages[i])return;
    el.querySelector('.text').textContent=d.messages[i].text;});
}
async function init(){
  try{
    const r=await fetch('/api/config'); const d=await r.json();
    NUMBERS=[['','全部号码','ALL NUMBERS']].concat((d.numbers||[]).map((n,i)=>[n,'号码'+(i+1),n]));
  }catch(e){}
  renderNums(); load();
}
init(); setInterval(load,10000);
</script></body></html>`

func main() {
	if len(mailboxes) == 0 {
		log.Fatal("缺少环境变量：GMAIL_USER / GMAIL_APP_PASSWORD（应用专用密码，只填在服务器 .env 里）")
	}
	if mailProtocol != "imap" && mailProtocol != "pop3" {
		log.Fatal("MAIL_PROTOCOL 只能是 imap 或 pop3")
	}
	startPoller()
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok gv-mail-backend " + mailProtocol + " v27"))
	})
	mux.HandleFunc("/bg.jpg", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.Write(bgJPG)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(pageHTML))
	})
	mux.HandleFunc("/api/config", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		json.NewEncoder(w).Encode(map[string]any{"numbers": myNumbers})
	})
	mux.HandleFunc("/api/messages", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		msgs, err := fetchMessages()
		if err != nil {
			json.NewEncoder(w).Encode(map[string]any{"error": err.Error(), "messages": []any{}})
			return
		}
		if want := normalizeNumber(r.URL.Query().Get("number")); want != "" {
			filtered := []displayMsg{}
			for _, m := range msgs {
				if m.Number == want {
					filtered = append(filtered, m)
				}
			}
			msgs = filtered
		}
		json.NewEncoder(w).Encode(map[string]any{"messages": msgs})
	})
	log.Printf("listening on %s:%s protocol=%s mailboxes=%d", listenAddr, port, mailProtocol, len(mailboxes))
	log.Fatal(http.ListenAndServe(listenAddr+":"+port, mux))
}
