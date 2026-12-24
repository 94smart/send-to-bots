// send-to-bots — dispatch tasks to email-addressable agents from your terminal, via email
//
// How it works: Muse has its own email address (Muse Mail). Mail from your
// verified address is treated as your instruction and executed asynchronously.
// This tool turns "send an email" into one terminal command; no login cookies are exported.
package main

import (
	"bufio"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/smtp"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"
)

const version = "0.4.1"
const keychainService = "send-to-bots"

type config struct {
	From string
	To   string
	Host string
	Port string
	User string
}

func configDir() string {
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "send-to-bots")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "send-to-bots")
}

func configPath() string { return filepath.Join(configDir(), "config") }

func loadConfig() config {
	var c config
	if data, err := os.ReadFile(configPath()); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			v = strings.TrimSpace(v)
			switch strings.TrimSpace(k) {
			case "FROM_EMAIL":
				c.From = v
			case "TO_EMAIL":
				c.To = v
			case "SMTP_HOST":
				c.Host = v
			case "SMTP_PORT":
				c.Port = v
			case "SMTP_USER":
				c.User = v
			}
		}
	}
	if v := os.Getenv("SEND_TO_BOTS_FROM"); v != "" {
		c.From = v
	}
	if v := os.Getenv("SEND_TO_BOTS_TO"); v != "" {
		c.To = v
	}
	if v := os.Getenv("SEND_TO_BOTS_SMTP_HOST"); v != "" {
		c.Host = v
	}
	if v := os.Getenv("SEND_TO_BOTS_SMTP_PORT"); v != "" {
		c.Port = v
	}
	if v := os.Getenv("SEND_TO_BOTS_SMTP_USER"); v != "" {
		c.User = v
	}
	if c.Host == "" && c.From != "" {
		c.Host = guessSMTPHost(c.From)
	}
	if c.Port == "" && c.Host != "" {
		c.Port = guessSMTPPort(c.Host)
	}
	if c.User == "" {
		c.User = c.From
	}
	return c
}

func (c config) save() error {
	if err := os.MkdirAll(configDir(), 0o700); err != nil {
		return err
	}
	body := fmt.Sprintf("FROM_EMAIL=%s\nTO_EMAIL=%s\nSMTP_HOST=%s\nSMTP_PORT=%s\nSMTP_USER=%s\n",
		c.From, c.To, c.Host, c.Port, c.User)
	return os.WriteFile(configPath(), []byte(body), 0o600)
}

func validEmail(s string) bool {
	at := strings.LastIndex(s, "@")
	return at > 0 && strings.Contains(s[at:], ".") && !strings.ContainsAny(s, " \t")
}

func guessSMTPHost(email string) string {
	switch {
	case strings.HasSuffix(email, "@gmail.com"), strings.HasSuffix(email, "@googlemail.com"):
		return "smtp.gmail.com"
	case strings.HasSuffix(email, "@outlook.com"), strings.HasSuffix(email, "@hotmail.com"), strings.HasSuffix(email, "@live.com"):
		return "smtp.office365.com"
	case strings.HasSuffix(email, "@qq.com"):
		return "smtp.qq.com"
	case strings.HasSuffix(email, "@163.com"):
		return "smtp.163.com"
	case strings.HasSuffix(email, "@126.com"):
		return "smtp.126.com"
	case strings.HasSuffix(email, "@icloud.com"), strings.HasSuffix(email, "@me.com"), strings.HasSuffix(email, "@mac.com"):
		return "smtp.mail.me.com"
	case strings.HasSuffix(email, "@yahoo.com"):
		return "smtp.mail.yahoo.com"
	default:
		if at := strings.LastIndex(email, "@"); at >= 0 {
			return "smtp." + email[at+1:]
		}
		return ""
	}
}

func guessSMTPPort(host string) string {
	switch host {
	case "smtp.qq.com", "smtp.163.com", "smtp.126.com", "smtp.mail.yahoo.com":
		return "465" // these providers are most reliable over direct SSL
	default:
		return "587"
	}
}

var errCancelled = errors.New("cancelled")

type prompter struct{ r *bufio.Reader }

func (p *prompter) ask(question, def string) (string, error) {
	if def != "" {
		fmt.Fprintf(os.Stderr, "%s [%s]: ", question, def)
	} else {
		fmt.Fprintf(os.Stderr, "%s: ", question)
	}
	line, err := p.r.ReadString('\n')
	if err != nil && line == "" {
		fmt.Fprintln(os.Stderr, tr("\n输入结束，配置取消。", "\nInput ended; setup cancelled."))
		return "", errCancelled
	}
	answer := strings.TrimSpace(line)
	if answer == "" {
		answer = def
	}
	return answer, nil
}

func isTTY(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func runSetup() (config, error) {
	c := loadConfig()
	p := &prompter{r: bufio.NewReader(os.Stdin)}
	fmt.Fprintln(os.Stderr, tr("配置 send-to-bots（回车使用方括号里的默认值，Ctrl-C 取消）", "Configure send-to-bots (Enter accepts the [default], Ctrl-C cancels)"))
	fmt.Fprintln(os.Stderr, tr("用之前确认: 已开通 Muse Mail，且发件邮箱已在 Muse Mail 设置里验证。", "Before you start: Muse Mail is enabled, and your sender address is verified in Muse Mail settings."))
	fmt.Fprintln(os.Stderr)

	var err error
	for !validEmail(c.From) {
		if c.From, err = p.ask(tr("你的发件邮箱（须已在 Muse Mail 设置里验证）", "Your sender email (must be verified in Muse Mail settings)"), c.From); err != nil {
			return c, err
		}
		if !validEmail(c.From) {
			fmt.Fprintln(os.Stderr, tr("  这看起来不是邮箱地址，再试一次。", "  That does not look like an email address; try again."))
			c.From = ""
		}
	}
	for !validEmail(c.To) {
		if c.To, err = p.ask(tr("你 Muse 的邮箱（形如 xxx@muse.ai）", "Your Muse's email (like xxx@muse.ai)"), c.To); err != nil {
			return c, err
		}
		if !validEmail(c.To) {
			fmt.Fprintln(os.Stderr, tr("  这看起来不是邮箱地址，再试一次。", "  That does not look like an email address; try again."))
			c.To = ""
		}
	}
	if !strings.HasSuffix(c.To, "@muse.ai") {
		fmt.Fprintln(os.Stderr, tr("  提醒: 收件地址不是 @muse.ai，请确认这是你 Muse 的邮箱。", "  Note: that is not an @muse.ai address; make sure it is your Muse's email."))
	}
	if c.Host == "" {
		c.Host = guessSMTPHost(c.From)
	}
	if c.Host, err = p.ask(tr("SMTP 服务器", "SMTP server"), c.Host); err != nil {
		return c, err
	}
	if c.Port == "" {
		c.Port = guessSMTPPort(c.Host)
	}
	if c.Port, err = p.ask(tr("SMTP 端口", "SMTP port"), c.Port); err != nil {
		return c, err
	}
	if c.User == "" {
		c.User = c.From
	}
	if c.User, err = p.ask(tr("SMTP 登录名（一般就是发件邮箱）", "SMTP login (usually your sender email)"), c.User); err != nil {
		return c, err
	}
	if err := c.save(); err != nil {
		return c, fmt.Errorf(tr("保存配置失败: %w", "Failed to save config: %w"), err)
	}
	fmt.Fprintf(os.Stderr, tr("\n配置已保存到 %s\n", "\nConfig saved to %s\n"), configPath())

	if strings.HasSuffix(c.From, "@gmail.com") {
		fmt.Fprintln(os.Stderr, tr("Gmail 需要应用专用密码（不是登录密码），在这里生成:", "Gmail needs an app password (not your login password); create one here:"))
		fmt.Fprintln(os.Stderr, "  https://myaccount.google.com/apppasswords")
	}

	if runtime.GOOS == "darwin" {
		save, err := p.ask(tr("现在把 SMTP 密码/应用专用密码存入 macOS 钥匙串吗？(Y/n)", "Store the SMTP/app password in the macOS Keychain now? (Y/n)"), "Y")
		if err != nil {
			return c, err
		}
		switch strings.ToLower(save) {
		case "n", "no":
			fmt.Fprintf(os.Stderr, tr("好的，之后运行这一条再存:\n  security add-generic-password -U -a %q -s %s -w\n", "OK, store it later with:\n  security add-generic-password -U -a %q -s %s -w\n"), c.User, keychainService)
		default:
			fmt.Fprintln(os.Stderr, tr("按提示粘贴密码（输入不回显，也不会进 shell 历史）:", "Paste the password at the prompt (not echoed, not in shell history):"))
			cmd := exec.Command("security", "add-generic-password", "-U", "-a", c.User, "-s", keychainService, "-w")
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			if err := cmd.Run(); err != nil {
				return c, fmt.Errorf(tr("存入钥匙串失败: %w", "Failed to store in Keychain: %w"), err)
			}
			fmt.Fprintln(os.Stderr, tr("密码已存入钥匙串。", "Password stored in Keychain."))
		}
	} else {
		fmt.Fprintln(os.Stderr, tr("当前系统没有 macOS 钥匙串。发信前请用这种方式提供密码:", "No macOS Keychain on this system. Provide the password before sending like this:"))
		fmt.Fprintln(os.Stderr, "  read -s SEND_TO_BOTS_SMTP_PASSWORD; export SEND_TO_BOTS_SMTP_PASSWORD   # zsh / bash")
	}

	// after setup, offer a test dispatch to confirm the whole path works
	test, err := p.ask(tr("现在发一封测试派活，确认 Muse 能收到吗？(Y/n)", "Send a test dispatch now to confirm Muse receives it? (Y/n)"), "Y")
	if err == nil && !strings.EqualFold(test, "n") && !strings.EqualFold(test, "no") {
		if err := dispatch(c, botProfile{Name: "muse", Email: c.To, Kind: "muse", Confirmed: true}, "", tr("测试派活：收到后请回复确认，并告诉我现在几点", "Test dispatch: please reply to confirm receipt, and tell me the current time"), "", false, true, loadBots()); err != nil {
			fmt.Fprintf(os.Stderr, tr("测试派活发送失败: %v\n", "Test dispatch failed: %v\n"), err)
			fmt.Fprintln(os.Stderr, tr("常见原因: 应用专用密码不对、SMTP 没开启、发件地址和验证地址不一致。", "Common causes: wrong app password, SMTP disabled, sender differs from the verified address."))
		} else {
			fmt.Fprintln(os.Stderr, tr("测试派活已发出。留意 Muse 的邮件回复或聊天里的汇报。", "Test dispatch sent. Watch for Muse's email reply or chat report."))
		}
	}
	fmt.Fprintln(os.Stderr, tr("\n配置完成。以后这样派活: send-to-bots \"任务内容\"", "\nSetup complete. Dispatch like this: send-to-bots \"task\""))
	return c, nil
}

func smtpPassword(c config) (string, error) {
	if pw := os.Getenv("SEND_TO_BOTS_SMTP_PASSWORD"); pw != "" {
		return pw, nil
	}
	if runtime.GOOS == "darwin" {
		out, err := exec.Command("security", "find-generic-password", "-a", c.User, "-s", keychainService, "-w").Output()
		if err == nil {
			return strings.TrimSpace(string(out)), nil
		}
	}
	return "", fmt.Errorf(tr("没有找到 SMTP 密码。运行 send-to-bots --setup 重新配置，或手动存入钥匙串:\n  security add-generic-password -U -a %q -s %s -w", "No SMTP password found. Run send-to-bots --setup, or store one manually:\n  security add-generic-password -U -a %q -s %s -w"), c.User, keychainService)
}

// encodeSubject encodes the subject as RFC 2047 encoded-words, splitting
// long subjects at character boundaries into folded lines of at most 75 chars.
func encodeSubject(subject string) string {
	const maxChunkBytes = 45 // 60 chars after base64, 72 with the =?UTF-8?B??= wrapper
	var words []string
	rest := subject
	for len(rest) > 0 {
		n := 0
		for n < len(rest) {
			_, size := utf8.DecodeRuneInString(rest[n:])
			if n+size > maxChunkBytes {
				break
			}
			n += size
		}
		if n == 0 {
			n = len(rest)
		}
		words = append(words, "=?UTF-8?B?"+base64.StdEncoding.EncodeToString([]byte(rest[:n]))+"?=")
		rest = rest[n:]
	}
	return strings.Join(words, "\r\n ")
}

// makeSubject builds the final subject per bot kind. Without an explicit
// subject it truncates the body's first line. Muse: [派活] / [派活][topic]
// so Muse can route it to the matching side chat. dot: plain subject,
func makeSubject(kind, subject, body, topic string) string {
	if subject == "" {
		first := strings.SplitN(body, "\n", 2)[0]
		// the routing line is not the task itself; skip it when truncating
		if topic != "" && strings.HasPrefix(first, "路由：") {
			if rest := strings.SplitN(body, "\n\n", 2); len(rest) == 2 {
				first = strings.SplitN(rest[1], "\n", 2)[0]
			}
		}
		runes := []rune(first)
		if len(runes) > 40 {
			runes = runes[:40]
		}
		if kind == "dot" {
			subject = string(runes)
		} else {
			subject = "[派活] " + string(runes)
		}
	}
	if topic != "" {
		base := strings.TrimPrefix(subject, "[派活] ")
		if kind == "dot" {
			subject = "[" + topic + "] " + base
		} else {
			subject = "[派活][" + topic + "] " + base
		}
	}
	return subject
}

func buildEmail(c config, subject, body string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\r\n", c.From)
	fmt.Fprintf(&b, "To: %s\r\n", c.To)
	fmt.Fprintf(&b, "Subject: %s\r\n", encodeSubject(subject))
	fmt.Fprintf(&b, "Date: %s\r\n", time.Now().Format("Mon, 02 Jan 2006 15:04:05 -0700"))
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n")
	b.WriteString("\r\n")
	b.WriteString(strings.ReplaceAll(body, "\n", "\r\n"))
	b.WriteString("\r\n")
	return b.String()
}

type loginAuth struct{ user, pass string }

func (a loginAuth) Start(*smtp.ServerInfo) (string, []byte, error) {
	return "LOGIN", nil, nil
}

func (a loginAuth) Next(fromServer []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	switch strings.ToLower(strings.TrimSpace(string(fromServer))) {
	case "username:":
		return []byte(a.user), nil
	case "password:":
		return []byte(a.pass), nil
	default:
		return nil, fmt.Errorf(tr("意外的 AUTH LOGIN 提示: %s", "Unexpected AUTH LOGIN prompt: %s"), fromServer)
	}
}

func sendMail(c config, password, email string) error {
	addr := net.JoinHostPort(c.Host, c.Port)
	tlsConfig := &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12}
	dialer := &net.Dialer{Timeout: 15 * time.Second}

	var conn net.Conn
	var err error
	if c.Port == "465" {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, tlsConfig)
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return fmt.Errorf(tr("连接 %s 失败: %w", "Failed to connect to %s: %w"), addr, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(60 * time.Second))

	client, err := smtp.NewClient(conn, c.Host)
	if err != nil {
		return err
	}
	defer client.Close()

	if c.Port != "465" {
		// non-465 ports must upgrade via STARTTLS before login; never send the password in plaintext
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return fmt.Errorf(tr("服务器 %s 不支持 STARTTLS，拒绝明文登录（密码会裸奔）。请改用 465 端口，或换支持 TLS 的 SMTP 服务器", "Server %s does not support STARTTLS; refusing plaintext login. Use port 465 or an SMTP server with TLS"), c.Host)
		}
		if err := client.StartTLS(tlsConfig); err != nil {
			return fmt.Errorf(tr("STARTTLS 失败: %w", "STARTTLS failed: %w"), err)
		}
	}
	ok, params := client.Extension("AUTH")
	if !ok {
		return fmt.Errorf(tr("服务器 %s 不支持 AUTH 登录，没法用账号密码发信", "Server %s does not support AUTH login; cannot send with username/password"), c.Host)
	}
	var auth smtp.Auth
	if strings.Contains(strings.ToUpper(params), "PLAIN") {
		auth = smtp.PlainAuth("", c.User, password, c.Host)
	} else {
		auth = loginAuth{user: c.User, pass: password}
	}
	if err := client.Auth(auth); err != nil {
		return fmt.Errorf(tr("SMTP 登录失败（密码或授权码不对？）: %w", "SMTP login failed (wrong password/app password?): %w"), err)
	}
	if err := client.Mail(c.From); err != nil {
		return err
	}
	if err := client.Rcpt(c.To); err != nil {
		return err
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := io.WriteString(w, email); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return client.Quit()
}

func dispatch(c config, bot botProfile, subject, body, topic string, dryRun, yes bool, book botBook) error {
	if topic != "" && bot.Kind == "muse" {
		body = "路由：" + topic + "（请在对应主题的旁聊里处理和汇报；没有就新建一个）\n\n" + body
	}
	subject = makeSubject(bot.Kind, subject, body, topic)
	if !dryRun {
		if err := confirmFirstSend(bot, yes); err != nil {
			return err
		}
	}
	email := buildEmail(c, subject, body)
	if dryRun {
		fmt.Fprintf(os.Stderr, tr("派给: %s（%s）<%s>，发件 %s\n", "To: %s (%s) <%s>, from %s\n"), bot.Name, bot.Kind, bot.Email, c.From)
		fmt.Fprintf(os.Stderr, tr("预期: %s\n", "Expect: %s\n"), bot.wakeNote())
		fmt.Fprintf(os.Stderr, tr("SMTP: %s:%s（登录名 %s）\n", "SMTP: %s:%s (login %s)\n"), c.Host, c.Port, c.User)
		fmt.Print(strings.ReplaceAll(email, "\r\n", "\n"))
		fmt.Fprintln(os.Stderr, tr("--- dry run，没有真发 ---", "--- dry run, nothing sent ---"))
		return nil
	}
	password, err := smtpPassword(c)
	if err != nil {
		return err
	}
	if c.Host == "smtp.gmail.com" {
		// Gmail app passwords are displayed with spaces; strip them before use
		password = strings.Join(strings.Fields(password), "")
	}
	if err := sendMail(c, password, email); err != nil {
		return err
	}
	markConfirmed(book, bot)
	fmt.Printf(tr("已派活给 %s（%s）\n", "Dispatched to %s (%s)\n"), bot.Name, bot.Kind)
	fmt.Printf(tr("  收件: %s\n", "  To: %s\n"), c.To)
	fmt.Printf(tr("  主题: %s\n", "  Subject: %s\n"), subject)
	fmt.Printf(tr("  正文: %d 行\n", "  Body: %d lines\n"), strings.Count(strings.TrimRight(body, "\n"), "\n")+1)
	fmt.Printf(tr("  预期: %s\n", "  Expect: %s\n"), bot.wakeNote())
	return nil
}

// Five-part template: spell out five things for big tasks, acceptance above all.
// Lines starting with # are guidance and never sent; empty sections are stripped; all empty cancels.
const taskTemplate = `# 五件套模板：填多少算多少，空着的段落会被去掉。
# 结果=做完什么样，依据=看什么材料，边界=什么不要碰，
# 交付=放哪/多长，验收=怎么算对。全部留空保存 = 取消，不发送。

结果：
依据：
边界：
交付：
验收：
`

var templateLabels = []string{"结果", "依据", "边界", "交付", "验收", "Result", "Basis", "Boundaries", "Delivery", "Acceptance"}

const taskTemplateEn = `# Five-part template: fill what you can; empty sections are stripped.
# Result = what done looks like, Basis = material to use, Boundaries = what not to touch,
# Delivery = where/how long, Acceptance = how to tell it is right. All empty = cancel.

Result:
Basis:
Boundaries:
Delivery:
Acceptance:
`

// parseTemplate turns the edited template into the body: drops # guidance
// and empty sections, keeps labels and multi-line content; free text outside labels stays in front.
func parseTemplate(text string) string {
	type section struct {
		label string
		lines []string
	}
	var preamble []string
	var sections []*section
	var cur *section
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		matched := false
		for _, label := range templateLabels {
			for _, colon := range []string{"：", ":"} {
				if strings.HasPrefix(trimmed, label+colon) {
					cur = &section{label: label, lines: []string{strings.TrimSpace(strings.TrimPrefix(trimmed, label+colon))}}
					sections = append(sections, cur)
					matched = true
					break
				}
			}
			if matched {
				break
			}
		}
		if matched {
			continue
		}
		if cur == nil {
			preamble = append(preamble, line)
		} else {
			cur.lines = append(cur.lines, line)
		}
	}
	var parts []string
	if p := strings.TrimSpace(strings.Join(preamble, "\n")); p != "" {
		parts = append(parts, p)
	}
	for _, s := range sections {
		content := strings.TrimSpace(strings.Join(s.lines, "\n"))
		if content == "" {
			continue
		}
		parts = append(parts, s.label+"："+content)
	}
	return strings.Join(parts, "\n")
}

// editTemplate opens the editor with the five-part template and returns the cleaned body.
// A non-empty prefill goes into the Result section.
func editTemplate(prefill string) (string, error) {
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		editor = "vi"
	}
	content := tr(taskTemplate, taskTemplateEn)
	if prefill != "" {
		content = strings.Replace(content, "结果：\n", "结果："+prefill+"\n", 1)
		content = strings.Replace(content, "Result:\n", "Result: "+prefill+"\n", 1)
	}
	f, err := os.CreateTemp("", "send-to-bots-*.txt")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	if _, err := f.WriteString(content); err != nil {
		f.Close()
		return "", err
	}
	f.Close()

	fields := strings.Fields(editor)
	cmd := exec.Command(fields[0], append(fields[1:], f.Name())...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf(tr("编辑器退出异常，没发: %w", "Editor exited abnormally; nothing sent: %w"), err)
	}
	data, err := os.ReadFile(f.Name())
	if err != nil {
		return "", err
	}
	body := parseTemplate(string(data))
	if strings.TrimSpace(body) == "" {
		return "", errors.New(tr("模板是空的，没发。", "Template is empty; nothing sent."))
	}
	return body, nil
}

func runInstall(name string) error {
	if name == "" {
		name = "send-to-bots"
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	self, err = filepath.EvalSymlinks(self)
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	binDir := filepath.Join(home, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return err
	}
	dest := filepath.Join(binDir, name)
	if self != dest {
		data, err := os.ReadFile(self)
		if err != nil {
			return err
		}
		if err := os.WriteFile(dest, data, 0o755); err != nil {
			return err
		}
	}
	fmt.Printf(tr("已安装到 %s\n", "Installed to %s\n"), dest)
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == binDir {
			fmt.Printf(tr("直接运行 %s 即可，第一次会引导你配置。\n", "Run %s to start; first run guides you through setup.\n"), name)
			return nil
		}
	}
	fmt.Print(tr("~/bin 还不在 PATH 里。在 ~/.zshrc（zsh）或 ~/.bashrc（bash）里加一行:\n", "~/bin is not on your PATH yet. Add this line to ~/.zshrc (zsh) or ~/.bashrc (bash):\n"))
	fmt.Printf("  export PATH=\"$HOME/bin:$PATH\"\n")
	fmt.Println(tr("然后重开终端，运行 ", "Then reopen your terminal and run ") + name + tr("，第一次会引导你配置。", "; first run guides you through setup."))
	return nil
}

const helpTextZh = `send-to-bots — 从终端异步给有邮箱的 agent 派活（通过邮件）

原理: Muse 有自己的邮箱（Muse Mail）。你从自己验证过的邮箱给它
发邮件，它会把邮件当作你下达的任务执行，结果异步回复。这个工具只是
把「发一封邮件」简化成一条终端命令，不需要导出任何登录 cookie。

用之前确认三件事:
  1. 已开通 Muse Mail，知道你 Muse 的邮箱（形如 xxx@muse.ai）。
  2. 已在 Muse Mail 设置里验证你的发件邮箱。没验证过的地址发来的
     邮件不会被当作你本人派活。注意用验证过的确切地址，别名
     （如 you+tag@gmail.com）不一定算数。
  3. 发件邮箱允许 SMTP 发信。Gmail 需要开启两步验证后生成
     「应用专用密码」: https://myaccount.google.com/apppasswords
     其他邮箱同理，多半需要授权码或应用专用密码，不是登录密码。

用法:
  send-to-bots "帮我查一下明天北京的天气"
  send-to-bots --bot dot "任务内容"        派给地址簿里的其他 agent
  send-to-bots dot "任务内容"              同上，第一个参数直接写 bot 名
  send-to-bots -s "博客选题" "围绕 AI 折腾想 5 个选题"
  send-to-bots --topic 博客 "想 5 个选题"   主题带 [博客]，Muse 路由到对应旁聊
  send-to-bots --edit                      打开编辑器填五件套模板（大活用）
  send-to-bots --edit "一句话"             一句话预填到模板的「结果」
  echo "任务内容" | send-to-bots
  send-to-bots < 任务.txt
  任务内容以 - 开头时用 -- 分隔: send-to-bots -- "-开头的内容"

bot 地址簿（给其他有邮箱的 agent 派活）:
  bot list                 查看地址簿
  bot add <名字> <邮箱>    添加，类型按域名猜（muse/dot/grok/duet/custom，
                           可用 --kind 指定；--from 指定该 bot 要求的发件邮箱）
  bot remove <名字>        移除
  bot default <名字>       设为默认收件 bot
  bot test <名字>          发一封测试派活
  --bot <名字>             本次派给这个 bot；首次真发会先确认，--yes 跳过

  各家接活方式不同: Muse 原生接活；OpenAI dot 只接 ChatGPT 账号
  邮箱的指令；Grok Bot 新邮件不叫醒它，要先建 routine 盯发件人，
  回复停在草稿等批准；Claude Duet 没有原生地址，需第三方 agent
  邮箱且几小时才查一次。发送回执会写清预期。

命令:
  --setup       配置收发邮箱和 SMTP（第一次运行会自动进入）
  --config      查看当前配置
  --install     把自己安装到 ~/bin（--name muse 可改命令名；
                注意和 Muse Code 的 muse 命令冲突）
  -e, --edit    打开 $VISUAL/$EDITOR（缺省 vi）填五件套模板：
                结果/依据/边界/交付/验收，空段落自动去掉
  --topic 主题  邮件主题加 [主题] 前缀，正文带路由说明
  --dry-run     只打印将要发出的邮件，不真发
  --lang zh|en  界面语言（默认按系统语言，SEND_TO_BOTS_LANG 可设）
--version     版本
  -h, --help    这份说明

也可以用环境变量临时覆盖配置:
  SEND_TO_BOTS_FROM / SEND_TO_BOTS_TO / SEND_TO_BOTS_SMTP_HOST / SEND_TO_BOTS_SMTP_PORT / SEND_TO_BOTS_SMTP_USER
  SEND_TO_BOTS_DRY_RUN=1 send-to-bots "测试"
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		if errors.Is(err, errCancelled) {
			os.Exit(1)
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	// --lang zh|en may appear anywhere; strip it first
	for i := 0; i < len(args); i++ {
		if args[i] == "--lang" && i+1 < len(args) {
			uiLang = normalizeLang(args[i+1])
			args = append(args[:i:i], args[i+2:]...)
			break
		}
		if strings.HasPrefix(args[i], "--lang=") {
			uiLang = normalizeLang(strings.TrimPrefix(args[i], "--lang="))
			args = append(args[:i:i], args[i+1:]...)
			break
		}
	}
	var subject, topic, installName, botName string
	var dryRun, edit, yes bool
	var bodyParts []string

	// the first argument may be a bot name (or a bot subcommand)
	if filepath.Base(os.Args[0]) == "send-to-bots" && len(args) > 0 {
		switch args[0] {
		case "list", "add", "remove", "rm", "default", "test":
			return runBotCommand(args)
		default:
			// treat the first argument as a bot name only if it matches the address
			// book (or muse); otherwise it is the task text for the default bot
			if !strings.HasPrefix(args[0], "-") {
				if _, ok := loadBots().find(args[0]); ok || args[0] == "muse" {
					botName = args[0]
					args = args[1:]
				}
			}
		}
	}
	// bot subcommands: address-book management
	if len(args) > 0 && args[0] == "bot" {
		return runBotCommand(args[1:])
	}

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--setup":
			_, err := runSetup()
			return err
		case "--config":
			c := loadConfig()
			if c.From == "" && c.To == "" {
				return errors.New(tr("还没有配置。运行: send-to-bots --setup", "Not configured yet. Run: send-to-bots --setup"))
			}
			fmt.Printf(tr("发件邮箱:   %s\nMuse 邮箱:  %s\nSMTP:       %s:%s（登录名 %s）\n配置文件:   %s\n", "From:       %s\nMuse email: %s\nSMTP:       %s:%s (login %s)\nConfig:     %s\n"),
				c.From, c.To, c.Host, c.Port, c.User, configPath())
			return nil
		case "--install":
			// --name may follow; scan for it first
			for j := i + 1; j < len(args); j++ {
				if args[j] == "--name" && j+1 < len(args) {
					installName = args[j+1]
				}
			}
			return runInstall(installName)
		case "--name":
			if i+1 >= len(args) {
				return errors.New(tr("--name 需要一个命令名", "--name needs a command name"))
			}
			installName = args[i+1]
			i++
		case "-s", "--subject":
			if i+1 >= len(args) {
				return errors.New(args[i] + tr(" 需要一个邮件主题", " needs a subject"))
			}
			subject = args[i+1]
			i++
		case "--topic":
			if i+1 >= len(args) {
				return errors.New(tr("--topic 需要一个主题名，如 --topic 博客", "--topic needs a topic name, e.g. --topic blog"))
			}
			topic = strings.TrimSpace(strings.NewReplacer("[", "", "]", "", "\n", " ", "\r", " ").Replace(args[i+1]))
			if topic == "" {
				return errors.New(tr("--topic 的主题名是空的", "--topic name is empty"))
			}
			i++
		case "-e", "--edit":
			edit = true
		case "--from":
			if i+1 >= len(args) {
				return errors.New(tr("--from 需要一个邮箱地址", "--from needs an email address"))
			}
			os.Setenv("SEND_TO_BOTS_FROM", args[i+1])
			i++
		case "--to":
			if i+1 >= len(args) {
				return errors.New(tr("--to 需要一个邮箱地址", "--to needs an email address"))
			}
			os.Setenv("SEND_TO_BOTS_TO", args[i+1])
			i++
		case "--bot":
			if i+1 >= len(args) {
				return errors.New(tr("--bot 需要一个 bot 名字（send-to-bots bot list 查看）", "--bot needs a bot name (see send-to-bots bot list)"))
			}
			botName = args[i+1]
			i++
		case "--yes":
			yes = true
		case "--dry-run":
			dryRun = true
		case "--version", "-v":
			fmt.Println("send-to-bots", version)
			return nil
		case "-h", "--help":
			fmt.Print(tr(helpTextZh, helpTextEn))
			return nil
		case "--":
			bodyParts = append(bodyParts, args[i+1:]...)
			i = len(args)
		default:
			if strings.HasPrefix(args[i], "-") && len(bodyParts) == 0 {
				return fmt.Errorf(tr("未知选项: %s（send-to-bots --help 查看用法）", "Unknown option: %s (see send-to-bots --help)"), args[i])
			}
			bodyParts = append(bodyParts, args[i])
		}
	}

	c := loadConfig()
	book := loadBots()
	// with a non-default bot, the main config only needs a sender identity; no Muse address required
	needMuseAddr := botName == "" || botName == "muse"
	if c.From == "" || (needMuseAddr && c.To == "" && book.Default == "") {
		if isTTY(os.Stdin) && isTTY(os.Stdout) {
			fmt.Fprintln(os.Stderr, tr("还没有配置收发邮箱，先配置一次。", "No sender/recipient configured yet; setting up first."))
			fmt.Fprintln(os.Stderr)
			var err error
			if c, err = runSetup(); err != nil {
				return err
			}
			if len(bodyParts) == 0 && !edit && isTTY(os.Stdin) {
				return nil // setup already sent the test dispatch
			}
		} else {
			return errors.New(tr("还没有配置收发邮箱。先在终端运行: send-to-bots --setup", "Not configured. Run send-to-bots --setup in a terminal first"))
		}
	}

	body := strings.Join(bodyParts, " ")
	if edit {
		// --edit opens the five-part template; a command-line sentence prefills Result
		var err error
		if body, err = editTemplate(body); err != nil {
			return err
		}
	} else if body == "" {
		if !isTTY(os.Stdin) {
			data, err := io.ReadAll(os.Stdin)
			if err != nil {
				return err
			}
			body = string(data)
		} else {
			fmt.Println(tr("用法: send-to-bots \"任务内容\"   或   send-to-bots --bot <bot名> \"任务内容\"", "Usage: send-to-bots \"task\"   or   send-to-bots --bot <name> \"task\""))
			fmt.Println(tr("bot 地址簿: send-to-bots bot list / bot add <名字> <邮箱>", "Address book: send-to-bots bot list / bot add <name> <email>"))
			fmt.Println(tr("大活可以 send-to-bots --edit 打开五件套模板填。", "For bigger tasks, send-to-bots --edit opens the five-part template."))
			fmt.Println(tr("第一次用先运行 send-to-bots --setup 配置。", "First time? Run send-to-bots --setup."))
			return nil
		}
	}
	if strings.TrimSpace(body) == "" {
		return errors.New(tr("任务内容是空的，没发。", "Task is empty; nothing sent."))
	}
	if os.Getenv("SEND_TO_BOTS_DRY_RUN") == "1" {
		dryRun = true
	}
	bot, err := resolveBot(c, book, botName)
	if err != nil {
		return err
	}
	return dispatch(configForBot(c, bot), bot, subject, body, topic, dryRun, yes, book)
}

const helpTextEn = `send-to-bots — dispatch tasks to email-addressable agents from your terminal

How it works: Muse has its own email address (Muse Mail). Mail from your
verified address is treated as your instruction and executed asynchronously.
This tool turns "send an email" into one terminal command. No login cookies
are exported, and no third-party service is involved.

Before you start, confirm three things:
1. Muse Mail is enabled and you know your Muse's email (like xxx@muse.ai).
2. Your sender address is verified in Muse Mail settings. Mail from an
   unverified address is not treated as your instruction. Use the exact
   verified address; aliases (you+tag@gmail.com) may not count.
3. Your sender mailbox allows SMTP. Gmail needs two-step verification plus
   an app password: https://myaccount.google.com/apppasswords
   Other providers likewise usually need an app password, not your login password.

Usage:
  send-to-bots "Check tomorrow's weather in Beijing"
  send-to-bots --bot dot "task"          dispatch to another agent in the address book
  send-to-bots dot "task"                same, bot name as first argument
  send-to-bots -s "Blog ideas" "Five post ideas about AI tinkering"
  send-to-bots --topic blog "Five ideas" subject gets [blog]; Muse routes it to that side chat
  send-to-bots --edit                    open the five-part template in your editor (big tasks)
  send-to-bots --edit "one line"         prefill the template's Result section
  echo "task" | send-to-bots
  send-to-bots < task.txt
  Task starting with -: separate with -- : send-to-bots -- "-leading task"

Bot address book (dispatch to other email-addressable agents):
  bot list                 show the address book
  bot add <name> <email>   add; type guessed from domain (muse/dot/grok/duet/custom,
                           override with --kind; --from sets the sender that bot requires)
  bot remove <name>        remove
  bot default <name>       set the default recipient bot
  bot test <name>          send a test dispatch
  --bot <name>             dispatch to this bot once; first real send asks, --yes skips

Agents differ: Muse takes tasks natively; an OpenAI dot only takes
instructions from the owning ChatGPT account email; Grok Bot is not woken by
new mail and needs a routine watching your sender, with replies waiting as
drafts; Claude Duet has no native address, needs a third-party agent mailbox,
and checks every few hours. The send receipt states the expectation.

Commands:
  --setup       configure sender/recipient and SMTP (first run enters this automatically)
  --config      show current config
  --install     install into ~/bin (--name muse renames the command;
                beware clashing with Muse Code's muse command)
  -e, --edit    open $VISUAL/$EDITOR (default vi) with the five-part template:
                Result/Basis/Boundaries/Delivery/Acceptance; empty sections are stripped
  --topic name  prefix the subject with [name] and add a routing line to the body
  --dry-run     print the email instead of sending
  --lang zh|en  interface language (default: system language; or SEND_TO_BOTS_LANG)
  --version     version
  -h, --help    this help

Environment variables can override config temporarily:
  SEND_TO_BOTS_FROM / SEND_TO_BOTS_TO / SEND_TO_BOTS_SMTP_HOST / SEND_TO_BOTS_SMTP_PORT / SEND_TO_BOTS_SMTP_USER
  SEND_TO_BOTS_DRY_RUN=1 send-to-bots "test"
`
