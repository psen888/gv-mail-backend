package main

import "testing"

func TestExtractCode(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Your verification code is 482913.", "482913"},
		{"您的验证码是 902184，5分钟内有效", "902184"},
		{"Your code is AbC123, expires soon", "AbC123"},
		{"验证码：X7K9P2，请勿泄露", "X7K9P2"},
		{"Your OTP is a1b2c3", "a1b2c3"},
		{"verification code: ABC-123", "ABC-123"},
		{"G-731205 is your Google verification code", "731205"},
		{"Use code K8m2Q9 to sign in", "K8m2Q9"},
		{"hello world, no code here", ""},
	}
	for _, c := range cases {
		if got := extractCode(c.in); got != c.want {
			t.Errorf("extractCode(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestExtractCodeGVFooter(t *testing.T) {
	// 模拟 GV 转发邮件：正文验证码 + 页脚邮编/topic 数字，不能误读页脚
	in1 := "Google Voice code:Zx9Qw8 您的账号 帮助中心 您收到此电子邮件 Google LLC 1600 Amphitheatre Pkwy Mountain View CA 94043 USA"
	if got := extractCode(in1); got != "Zx9Qw8" {
		t.Errorf("got %q want Zx9Qw8", got)
	}
	in2 := "<https://voice.google.com>\n验证码A3b9K2\n您的账号 <https://voice.google.com> 帮助中心\n<https://support.google.com/voice#topic=1707989>\nGoogle LLC 1600 Amphitheatre Pkwy Mountain View CA 94043 USA"
	if got := extractCode(in2); got != "A3b9K2" {
		t.Errorf("got %q want A3b9K2", got)
	}
}

func TestStripNoiseDisplay(t *testing.T) {
	in := "Google Voice code:Zx9Qw8 您的账号 帮助中心 帮助论坛 您收到此电子邮件，是因为您曾表示愿意接收有关短信的电子邮件通知。如果您不希望日后再收到这类电子邮件，请更新您的电子邮件通知设置。 Google LLC 1600 Amphitheatre Pkwy Mountain View CA 94043 USA"
	if got := stripNoise(in); got != "Google Voice code:Zx9Qw8" {
		t.Errorf("stripNoise = %q", got)
	}
}

func TestStripNoiseReplyFooter(t *testing.T) {
	in := "验证码A3b9K2\n如要回复此消息，请在移动设备或计算机上启动 Google Voice (https://voice.google.com)。\n要回复此短信，请回复此电子邮件或访问 Google Voice。"
	if got := stripNoise(in); got != "验证码A3b9K2" {
		t.Errorf("stripNoise = %q", got)
	}
}

func TestParseGVNumber(t *testing.T) {
	from := "(313) 307-4667 <18888888888.13133074667.abc123@txt.voice.google.com>"
	if got := parseGVNumber(from, "", ""); got != "8888888888" {
		t.Errorf("got %q", got)
	}
	from2 := "(313) 307-4667 <11112223333.13133074667.xyz@txt.voice.google.com>"
	if got := parseGVNumber(from2, "", ""); got != "1112223333" {
		t.Errorf("got %q", got)
	}
	if got := parseGVNumber("someone@example.com", "hello", ""); got != "" {
		t.Errorf("got %q want empty", got)
	}
}

func TestParseGVNumberFormats(t *testing.T) {
	if got := parseGVNumber("Google Voice <voice-noreply@google.com>", "New text", "To: 8888888888"); got != "8888888888" {
		t.Errorf("got %q", got)
	}
	if got := parseGVNumber("(888) 888-8888", "", ""); got != "8888888888" {
		t.Errorf("got %q", got)
	}
}

func TestParseMail(t *testing.T) {
	raw := "From: (313) 307-4667 <18888888888.13133074667.abc@txt.voice.google.com>\r\n" +
		"Subject: =?UTF-8?B?5pS25Yiw5p2l55qE5paw55+t5L+h?=\r\n" +
		"Date: Tue, 08 Dec 2026 18:42:00 +0800\r\n" +
		"Content-Type: text/plain; charset=UTF-8\r\n\r\n" +
		"Google Voice code:Zx9Qw8 您的账号 帮助中心 Google LLC 1600 Amphitheatre Pkwy\r\n"
	m, _, ok := parseMail([]byte(raw))
	if !ok || m.Code != "Zx9Qw8" || m.Number != "8888888888" {
		t.Errorf("parseMail = %+v ok=%v", m, ok)
	}
	if m.Text != "Google Voice code:Zx9Qw8" {
		t.Errorf("text = %q", m.Text)
	}
}

func TestIsGVForwarded(t *testing.T) {
	if !isGVForwarded("(313) 307-4667 <18888888888.13133074667.abc@txt.voice.google.com>") {
		t.Error("GV forwarded mail should pass")
	}
	if isGVForwarded("Google <no-reply@accounts.google.com>") {
		t.Error("mailbox own verification mail should be filtered out")
	}
}

func TestParseNumbers(t *testing.T) {
	got := parseNumbers("+1 8888888888, 1112223333;4445556666,8888888888")
	want := []string{"8888888888", "1112223333", "4445556666"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
	if len(parseNumbers("")) != 1 {
		t.Error("empty should fall back to defaults")
	}
}
