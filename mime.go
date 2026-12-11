package main

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"time"
)

var wordDecoder = &mime.WordDecoder{}

func decodeHeader(s string) string {
	if d, err := wordDecoder.DecodeHeader(s); err == nil {
		return d
	}
	return s
}

// parseMail 解析一封原始邮件，返回展示结构和邮件日期。
func parseMail(raw []byte) (displayMsg, time.Time, bool) {
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return displayMsg{}, time.Time{}, false
	}
	from := decodeHeader(msg.Header.Get("From"))
	subject := decodeHeader(msg.Header.Get("Subject"))
	date, _ := msg.Header.Date()
	var headers strings.Builder
	for k, vs := range msg.Header {
		for _, v := range vs {
			headers.WriteString(k + ": " + v + "\n")
		}
	}
	text := strings.TrimSpace(readBody(msg.Header.Get("Content-Type"),
		msg.Header.Get("Content-Transfer-Encoding"), msg.Body))
	if text == "" {
		text = subject
	}
	text = stripNoise(text)
	if len(text) > 1000 {
		text = text[:1000]
	}
	m := displayMsg{
		From: from, Subject: subject,
		Time: date.Format("2006-01-02 15:04:05"), Text: text,
		Code:   extractCode(text),
		Number: parseGVNumber(from, subject, headers.String()+" "+text),
	}
	return m, date, true
}

func readBody(contentType, encoding string, body io.Reader) string {
	mediaType, params, _ := mime.ParseMediaType(contentType)
	if strings.HasPrefix(mediaType, "multipart/") {
		mr := multipart.NewReader(body, params["boundary"])
		var texts []string
		for {
			part, err := mr.NextPart()
			if err != nil {
				break
			}
			t := readBody(part.Header.Get("Content-Type"),
				part.Header.Get("Content-Transfer-Encoding"), part)
			if strings.TrimSpace(t) != "" {
				texts = append(texts, t)
			}
		}
		return strings.Join(texts, "\n")
	}
	if mediaType != "" && mediaType != "text/plain" {
		return "" // 只取纯文本正文，跳过 HTML
	}
	var r io.Reader = body
	switch strings.ToLower(encoding) {
	case "base64":
		r = base64.NewDecoder(base64.StdEncoding, body)
	case "quoted-printable":
		r = quotedprintable.NewReader(body)
	}
	b, _ := io.ReadAll(io.LimitReader(r, 200*1024))
	return string(b)
}
