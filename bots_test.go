package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGuessKind(t *testing.T) {
	cases := map[string]string{
		"x@muse.ai":          "muse",
		"x@dotmail.com":      "dot",
		"x@acme.dotmail.com": "dot",
		"x@mail.grokbot.com": "grok",
		"x@agentmail.to":     "custom",
		"x@example.com":      "custom",
	}
	for email, want := range cases {
		if got := guessKind(email); got != want {
			t.Errorf("guessKind(%s) = %s, want %s", email, got, want)
		}
	}
}

func TestMakeSubjectPerKind(t *testing.T) {
	if got := makeSubject("dot", "", "查天气", ""); got != "查天气" {
		t.Errorf("dot subject = %q", got)
	}
	if got := makeSubject("dot", "", "想选题", "博客"); got != "[博客] 想选题" {
		t.Errorf("dot topic subject = %q", got)
	}
	if got := makeSubject("grok", "", "查天气", ""); got != "[派活] 查天气" {
		t.Errorf("grok subject = %q", got)
	}
	if got := makeSubject("duet", "周报", "正文", ""); got != "周报" {
		t.Errorf("duet explicit subject = %q", got)
	}
}

func TestResolveBotImplicitMuseAndDefault(t *testing.T) {
	c := config{From: "me@example.com", To: "x@muse.ai"}
	bot, err := resolveBot(c, botBook{}, "")
	if err != nil || bot.Name != "muse" || bot.Email != "x@muse.ai" || !bot.Confirmed {
		t.Errorf("implicit muse = %+v, %v", bot, err)
	}
	book := botBook{Default: "dot", Bots: []botProfile{{Name: "dot", Email: "d@dotmail.com", Kind: "dot"}}}
	bot, err = resolveBot(c, book, "")
	if err != nil || bot.Name != "dot" {
		t.Errorf("default bot = %+v, %v", bot, err)
	}
	if _, err := resolveBot(c, book, "nope"); err == nil {
		t.Error("unknown bot should error")
	}
}

func TestConfigForBotSenderIdentity(t *testing.T) {
	c := config{From: "me@gmail.com", To: "x@muse.ai", Host: "smtp.gmail.com", Port: "587", User: "me@gmail.com"}
	bot := botProfile{Name: "dot", Email: "d@dotmail.com", Kind: "dot", From: "me@qq.com"}
	got := configForBot(c, bot)
	if got.To != "d@dotmail.com" || got.From != "me@qq.com" || got.Host != "smtp.qq.com" || got.Port != "465" || got.User != "me@qq.com" {
		t.Errorf("configForBot = %+v", got)
	}
	same := configForBot(c, botProfile{Name: "muse", Email: "x@muse.ai", Kind: "muse"})
	if same.Host != "smtp.gmail.com" || same.From != "me@gmail.com" {
		t.Errorf("same identity should keep SMTP: %+v", same)
	}
}

func TestBotBookRoundtrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	book := botBook{Default: "dot"}
	book.upsert(botProfile{Name: "dot", Email: "d@dotmail.com", Kind: "dot"})
	book.upsert(botProfile{Name: "grok", Email: "g@mail.grokbot.com", Kind: "grok", Confirmed: true})
	if err := book.save(); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(dir, "send-to-bots", "bots.json"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("bots.json mode = %v, want 600", fi.Mode().Perm())
	}
	loaded := loadBots()
	if loaded.Default != "dot" || len(loaded.Bots) != 2 {
		t.Errorf("loaded = %+v", loaded)
	}
	if bot, ok := loaded.find("grok"); !ok || !bot.Confirmed {
		t.Errorf("grok = %+v ok=%v", bot, ok)
	}
}

func TestConfirmFirstSendNonTTY(t *testing.T) {
	// test stdin is not a terminal: unconfirmed bots must error, confirmed/--yes pass
	bot := botProfile{Name: "dot", Email: "d@dotmail.com", Kind: "dot"}
	if err := confirmFirstSend(bot, false); err == nil {
		t.Error("unconfirmed bot without --yes should error in non-TTY")
	}
	if err := confirmFirstSend(bot, true); err != nil {
		t.Errorf("--yes should pass: %v", err)
	}
	bot.Confirmed = true
	if err := confirmFirstSend(bot, false); err != nil {
		t.Errorf("confirmed bot should pass: %v", err)
	}
}
