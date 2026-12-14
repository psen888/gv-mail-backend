package main

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"io"
	"log"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------- 缓存 + 过滤 ----------
var (
	cacheMu    sync.Mutex
	cacheAt    time.Time
	cacheMsgs  []displayMsg
	refreshing bool
)

// fetchMessages 立即返回缓存，过期时后台刷新，不让页面等 IMAP。
func fetchMessages() ([]displayMsg, error) {
	cacheMu.Lock()
	if cacheMsgs != nil {
		msgs := cacheMsgs
		stale := time.Since(cacheAt) > 15*time.Second
		needRefresh := stale && !refreshing
		if needRefresh {
			refreshing = true
		}
		cacheMu.Unlock()
		if needRefresh {
			go func() {
				refreshMessages()
				cacheMu.Lock()
				refreshing = false
				cacheMu.Unlock()
			}()
		}
		return msgs, nil
	}
	cacheMu.Unlock()
	return refreshMessages()
}

// startPoller 后台每 20 秒预刷新缓存，页面打开直接有数据。
func startPoller() {
	go func() {
		refreshMessages()
		t := time.NewTicker(10 * time.Second)
		for range t.C {
			cacheMu.Lock()
			if refreshing {
				cacheMu.Unlock()
				continue
			}
			refreshing = true
			cacheMu.Unlock()
			refreshMessages()
			cacheMu.Lock()
			refreshing = false
			cacheMu.Unlock()
		}
	}()
}

var refreshMu sync.Mutex

var (
	uidCacheMu  sync.Mutex
	uidRawCache = map[string][]byte{}
)

func refreshMessages() ([]displayMsg, error) {
	refreshMu.Lock()
	defer refreshMu.Unlock()

	var raws [][]byte
	var lastErr error
	for _, mb := range mailboxes {
		var r [][]byte
		var err error
		if mailProtocol == "pop3" {
			r, err = popFetch(mb.user, mb.pass)
		} else {
			r, err = imapFetch(mb.user, mb.pass)
		}
		if err != nil {
			log.Printf("refresh mailbox failed: %v", err)
			lastErr = err
			continue
		}
		raws = append(raws, r...)
	}
	if len(raws) == 0 && lastErr != nil {
		return nil, lastErr
	}
	cutoff := time.Now().Add(-24 * time.Hour)
	msgs := []displayMsg{}
	for _, raw := range raws {
		m, date, ok := parseMail(raw)
		if !ok {
			log.Printf("mail dropped: parse failed")
			continue
		}
		if !date.IsZero() && date.Before(cutoff) {
			log.Printf("mail dropped: older than 24h date=%s number=%s", m.Time, m.Number)
			continue // 只读最近 24 小时
		}
		if !isGVForwarded(m.From) {
			log.Printf("mail dropped: not GV forwarded date=%s", m.Time)
			continue // 只读 GV 转发到邮箱的短信，邮箱自己收到的验证码不显示
		}
		if m.Code == "" {
			log.Printf("mail dropped: no verification code date=%s number=%s", m.Time, m.Number)
			continue // 只显示包含验证码的邮件，推广短信不显示
		}
		log.Printf("mail kept: date=%s number=%s hasCode=%v textLen=%d", m.Time, m.Number, m.Code != "", len(m.Text))
		msgs = append(msgs, m)
	}
	seenMsg := map[string]bool{}
	deduped := msgs[:0]
	for _, msg := range msgs {
		key := msg.Number + "|" + msg.Time + "|" + msg.Code + "|" + msg.Text
		if seenMsg[key] {
			continue
		}
		seenMsg[key] = true
		deduped = append(deduped, msg)
	}
	msgs = deduped
	sort.SliceStable(msgs, func(i, j int) bool { return msgs[i].Time > msgs[j].Time })
	if len(msgs) > maxFetch {
		msgs = msgs[:maxFetch]
	}
	cacheMu.Lock()
	cacheAt, cacheMsgs = time.Now(), msgs
	cacheMu.Unlock()
	log.Printf("refresh mail ok: %d messages", len(msgs))
	return msgs, nil
}

func dialTLS(host string) (net.Conn, *bufio.Reader, error) {
	name, _, _ := net.SplitHostPort(host)
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 15 * time.Second}, "tcp", host,
		&tls.Config{ServerName: name, MinVersion: tls.VersionTLS12})
	if err != nil {
		return nil, nil, err
	}
	conn.SetDeadline(time.Now().Add(60 * time.Second))
	return conn, bufio.NewReader(conn), nil
}

func quote(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}

// ---------- IMAP ----------
// 最小 IMAP 客户端：LOGIN -> SELECT INBOX -> UID SEARCH SINCE -> UID FETCH BODY.PEEK[]
// BODY.PEEK 不会把邮件标成已读。
func imapFetch(user, pass string) ([][]byte, error) {
	conn, r, err := dialTLS(imapHost)
	if err != nil {
		return nil, fmt.Errorf("连接 IMAP 失败: %w", err)
	}
	defer conn.Close()
	if _, err := r.ReadString('\n'); err != nil { // greeting
		return nil, err
	}
	tag := 0
	cmd := func(format string, args ...any) (string, []string, error) {
		tag++
		t := fmt.Sprintf("a%d", tag)
		fmt.Fprintf(conn, "%s %s\r\n", t, fmt.Sprintf(format, args...))
		var lines []string
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return t, lines, err
			}
			if strings.HasPrefix(line, t+" ") {
				if !strings.Contains(line, " OK") {
					return t, lines, fmt.Errorf("IMAP 命令失败: %s", strings.TrimSpace(line))
				}
				return t, lines, nil
			}
			lines = append(lines, line)
		}
	}
	if _, _, err := cmd("LOGIN %s %s", quote(user), quote(pass)); err != nil {
		return nil, fmt.Errorf("IMAP 登录失败（检查应用专用密码和 IMAP 是否开启）: %w", err)
	}
	defer func() { fmt.Fprintf(conn, "a999 LOGOUT\r\n") }()
	if _, _, err := cmd("SELECT INBOX"); err != nil {
		return nil, err
	}
	// 两路搜索取并集：Gmail 搜索找全 GV 转发邮件；SINCE 找最新邮件，
	// 避免 Gmail 搜索索引延迟导致刚到的邮件几分钟内搜不到。
	parseUIDs := func(lines []string) []string {
		var out []string
		for _, l := range lines {
			if strings.HasPrefix(l, "* SEARCH") {
				out = append(out, strings.Fields(strings.TrimPrefix(l, "* SEARCH"))...)
			}
		}
		return out
	}
	uidSet := map[string]bool{}
	if _, lines, err := cmd("UID SEARCH X-GM-RAW %s", quote("from:(txt.voice.google.com OR voice-noreply@google.com) newer_than:2d")); err == nil {
		for _, u := range parseUIDs(lines) {
			uidSet[u] = true
		}
	}
	since := time.Now().Add(-48 * time.Hour).Format("02-Jan-2006")
	_, lines, err := cmd("UID SEARCH SINCE %s", since)
	if err != nil {
		return nil, err
	}
	recent := parseUIDs(lines)
	if len(recent) > 100 {
		recent = recent[len(recent)-100:]
	}
	for _, u := range recent {
		uidSet[u] = true
	}
	var uids []string
	for u := range uidSet {
		uids = append(uids, u)
	}
	sort.Slice(uids, func(i, j int) bool {
		a, _ := strconv.Atoi(uids[i])
		b, _ := strconv.Atoi(uids[j])
		return a < b
	})
	log.Printf("imap search found %d uids", len(uids))
	if len(uids) > maxFetch {
		uids = uids[len(uids)-maxFetch:]
	}
	// 增量下载：已下载过的邮件用缓存，每轮只下新邮件，最新验证码更快出现
	uidCacheMu.Lock()
	defer uidCacheMu.Unlock()
	seen := map[string]bool{}
	var raws [][]byte
	newCount := 0
	for _, uid := range uids {
		seen[user+"|"+uid] = true
		if raw, ok := uidRawCache[user+"|"+uid]; ok {
			raws = append(raws, raw)
			continue
		}
		raw, err := imapFetchOne(conn, r, uid)
		if err != nil {
			log.Printf("imap fetch uid=%s failed: %v", uid, err)
			continue
		}
		if len(raw) > 0 {
			uidRawCache[user+"|"+uid] = raw
			raws = append(raws, raw)
			newCount++
		}
	}
	for key := range uidRawCache {
		if strings.HasPrefix(key, user+"|") && !seen[key] {
			delete(uidRawCache, key)
		}
	}
	if newCount > 0 {
		log.Printf("imap fetched %d new messages", newCount)
	}
	return raws, nil
}

func imapFetchOne(conn net.Conn, r *bufio.Reader, uid string) ([]byte, error) {
	conn.SetDeadline(time.Now().Add(60 * time.Second))
	fmt.Fprintf(conn, "f%s UID FETCH %s (BODY.PEEK[])\r\n", uid, uid)
	var raw []byte
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(line, "f"+uid+" ") {
			if !strings.Contains(line, " OK") {
				return nil, fmt.Errorf("fetch %s: %s", uid, strings.TrimSpace(line))
			}
			return raw, nil
		}
		// literal 只出现在 FETCH 响应头行：* n FETCH (UID x BODY[] {12345}
		if strings.HasPrefix(line, "* ") && strings.Contains(line, "FETCH") {
			trimmed := strings.TrimSpace(line)
			if i := strings.LastIndex(trimmed, "{"); i >= 0 && strings.HasSuffix(trimmed, "}") {
				n, err := strconv.Atoi(trimmed[i+1 : len(trimmed)-1])
				if err == nil && n > 0 && n < 5*1024*1024 {
					buf := make([]byte, n)
					if _, err := io.ReadFull(r, buf); err != nil {
						return nil, err
					}
					raw = append(raw, buf...)
				}
			}
		}
	}
}

// ---------- POP3 ----------
// 最小 POP3 客户端：USER/PASS -> STAT -> RETR 最近 N 封 -> QUIT（不发 DELE，不删邮件）
func popFetch(user, pass string) ([][]byte, error) {
	conn, r, err := dialTLS(popHost)
	if err != nil {
		return nil, fmt.Errorf("连接 POP3 失败: %w", err)
	}
	defer conn.Close()
	readOK := func() (string, error) {
		line, err := r.ReadString('\n')
		if err != nil {
			return "", err
		}
		if !strings.HasPrefix(line, "+OK") {
			return line, fmt.Errorf("POP3 错误: %s", strings.TrimSpace(line))
		}
		return line, nil
	}
	if _, err := readOK(); err != nil {
		return nil, err
	}
	fmt.Fprintf(conn, "USER %s\r\n", user)
	if _, err := readOK(); err != nil {
		return nil, err
	}
	fmt.Fprintf(conn, "PASS %s\r\n", pass)
	if _, err := readOK(); err != nil {
		return nil, fmt.Errorf("POP3 登录失败（检查应用专用密码和 POP 是否开启）: %w", err)
	}
	defer func() { fmt.Fprintf(conn, "QUIT\r\n") }()
	fmt.Fprintf(conn, "STAT\r\n")
	line, err := readOK()
	if err != nil {
		log.Printf("refresh mail failed: %v", err)
		return nil, err
	}
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return nil, fmt.Errorf("POP3 STAT 异常: %s", line)
	}
	total, _ := strconv.Atoi(fields[1])
	start := total - maxFetch + 1
	if start < 1 {
		start = 1
	}
	var raws [][]byte
	for i := total; i >= start; i-- {
		fmt.Fprintf(conn, "RETR %d\r\n", i)
		if _, err := readOK(); err != nil {
			continue
		}
		var buf strings.Builder
		for {
			l, err := r.ReadString('\n')
			if err != nil {
				break
			}
			if l == ".\r\n" || l == ".\n" {
				break
			}
			if strings.HasPrefix(l, "..") {
				l = l[1:] // POP3 dot-stuffing 还原：去掉多加的一个点
			}
			buf.WriteString(l)
		}
		raws = append(raws, []byte(buf.String()))
	}
	return raws, nil
}

// isGVForwarded 判断是不是 Google Voice 转发的短信邮件。
func isGVForwarded(from string) bool {
	f := strings.ToLower(from)
	return strings.Contains(f, "@txt.voice.google.com") || strings.Contains(f, "voice-noreply@google.com")
}
