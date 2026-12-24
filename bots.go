package main

// bot 地址簿：给有邮箱的 agent 派活。
//
// 同样是「有邮箱」，各家接活方式不同，profile 里记下类型，
// 发送时按类型生成主题，并在回执里写清唤醒/回复预期：
//
//   muse   原生 @muse.ai，验证过的发件地址才算本人派活，主题带
//          [派活][主题] 和路由行，Muse 路由到对应主题的旁聊。
//   dot    OpenAI dot 的 @dotmail.com，只接拥有它的 ChatGPT 账号
//          邮箱发来的指令，普通主题即可，邮件回复。
//   grok   Grok Bot 的 @mail.grokbot.com，新邮件不会叫醒 Bot，
//          靠预先建好的 routine 盯发件人触发，回复停在草稿等批准。
//   duet   Claude Duet 没有原生地址，一般是 AgentMail 等第三方
//          agent 邮箱；它几小时查一次，入站邮件按不可信输入处理，
//          需先在 Duet 里立好「此地址来信是我的派活」的规矩。
//   custom 其他任何能收邮件的 agent。

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type botProfile struct {
	Name      string `json:"name"`
	Email     string `json:"email"`
	Kind      string `json:"kind"`
	From      string `json:"from,omitempty"` // 该 bot 要求的发件身份，空=用主配置
	Confirmed bool   `json:"confirmed,omitempty"`
}

type botBook struct {
	Default string       `json:"default,omitempty"`
	Bots    []botProfile `json:"bots,omitempty"`
}

func botsPath() string { return filepath.Join(configDir(), "bots.json") }

func loadBots() botBook {
	var book botBook
	if data, err := os.ReadFile(botsPath()); err == nil {
		_ = json.Unmarshal(data, &book)
	}
	return book
}

func (b botBook) save() error {
	if err := os.MkdirAll(configDir(), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(botsPath(), append(data, '\n'), 0o600)
}

func (b botBook) find(name string) (botProfile, bool) {
	for _, bot := range b.Bots {
		if bot.Name == name {
			return bot, true
		}
	}
	return botProfile{}, false
}

func guessKind(email string) string {
	switch {
	case strings.HasSuffix(email, "@muse.ai"):
		return "muse"
	case strings.HasSuffix(email, "@dotmail.com"), strings.Contains(email, ".dotmail.com"):
		return "dot"
	case strings.HasSuffix(email, "@mail.grokbot.com"):
		return "grok"
	default:
		return "custom"
	}
}

func validKind(kind string) bool {
	switch kind {
	case "muse", "dot", "grok", "duet", "custom":
		return true
	}
	return false
}

// wakeNote 是回执里给人看的预期：这个 bot 怎么被叫醒、怎么回复。
func (bot botProfile) wakeNote() string {
	switch bot.Kind {
	case "muse":
		return tr("原生接活，结果以邮件回复或在 Muse 聊天里汇报", "Takes tasks natively; replies by email or reports in Muse chat")
	case "dot":
		return tr("dot 只接 ChatGPT 账号邮箱的指令，邮件回复", "A dot only takes instructions from the owning ChatGPT account email; replies by email")
	case "grok":
		return tr("新邮件不叫醒 Grok Bot，靠 routine 触发；回复会停在草稿等你批准", "New mail does not wake Grok Bot; a routine must trigger it, and replies wait as drafts for your approval")
	case "duet":
		return tr("Duet 几小时查一次邮箱，不保证当任务执行（需先在 Duet 里立好规矩）", "Duet checks mail every few hours and may not treat it as a task (set a standing rule in Duet first)")
	default:
		return tr("对方收到邮件后自行处理，回复方式取决于对方", "The recipient handles the email on its own; reply behavior depends on it")
	}
}

// resolveBot 按名字找 bot。空名字用默认 bot；地址簿里没有默认时
// 用主配置的 Muse 地址（v0.2 旧行为）。
func resolveBot(c config, book botBook, name string) (botProfile, error) {
	if name == "" {
		name = book.Default
	}
	if name == "" || name == "muse" {
		if bot, ok := book.find("muse"); ok && name == "muse" {
			return bot, nil
		}
		if name == "" || name == "muse" {
			if c.To == "" {
				return botProfile{}, errors.New(tr("还没有配置 Muse 地址。先运行 send-to-bots --setup，或用 bot add 添加一个 bot", "No Muse address configured. Run send-to-bots --setup, or add a bot with bot add"))
			}
			return botProfile{Name: "muse", Email: c.To, Kind: "muse", Confirmed: true}, nil
		}
	}
	bot, ok := book.find(name)
	if !ok {
		return botProfile{}, fmt.Errorf(tr("地址簿里没有叫 %q 的 bot。send-to-bots bot list 查看，或 bot add %s <邮箱> 添加", "No bot named %q. See send-to-bots bot list, or add it with bot add %s <email>"), name, name)
	}
	return bot, nil
}

// configForBot 算出给这个 bot 发信实际用的配置：收件人换成 bot 地址；
// profile 指定了发件身份且和主配置不同时，SMTP 按该身份重新猜，
// 密码按该账号查钥匙串（服务名不变，账号不同）。
func configForBot(c config, bot botProfile) config {
	c.To = bot.Email
	if bot.From != "" && bot.From != c.From {
		c.From = bot.From
		c.Host = guessSMTPHost(bot.From)
		c.Port = guessSMTPPort(c.Host)
		c.User = bot.From
	}
	return c
}

func (b *botBook) upsert(bot botProfile) {
	for i, existing := range b.Bots {
		if existing.Name == bot.Name {
			b.Bots[i] = bot
			return
		}
	}
	b.Bots = append(b.Bots, bot)
	sort.Slice(b.Bots, func(i, j int) bool { return b.Bots[i].Name < b.Bots[j].Name })
}

// confirmFirstSend 首次给新 bot 真发前确认一次，防地址簿写错派错人。
func confirmFirstSend(bot botProfile, yes bool) error {
	if bot.Confirmed || yes {
		return nil
	}
	if !isTTY(os.Stdin) {
		return fmt.Errorf(tr("第一次给 %s <%s> 派活，需要确认。终端里运行一次，或加 --yes", "First dispatch to %s <%s> needs confirmation. Run once in a terminal, or pass --yes"), bot.Name, bot.Email)
	}
	p := &prompter{r: bufio.NewReader(os.Stdin)}
	answer, err := p.ask(fmt.Sprintf(tr("第一次给 %s <%s>（%s）派活，确认发送吗？(y/N)", "First dispatch to %s <%s> (%s). Send? (y/N)"), bot.Name, bot.Email, bot.Kind), "N")
	if err != nil {
		return err
	}
	if !strings.EqualFold(answer, "y") && !strings.EqualFold(answer, "yes") {
		return errors.New(tr("已取消，没发。", "Cancelled; nothing sent."))
	}
	return nil
}

func markConfirmed(book botBook, bot botProfile) {
	if bot.Confirmed {
		return
	}
	if _, ok := book.find(bot.Name); !ok {
		return // 隐含的 muse bot 不入簿
	}
	bot.Confirmed = true
	book.upsert(bot)
	_ = book.save()
}

// runBotCommand 处理 bot 子命令：list / add / remove / default / test。
func runBotCommand(args []string) error {
	book := loadBots()
	c := loadConfig()
	if len(args) == 0 {
		args = []string{"list"}
	}
	switch args[0] {
	case "list":
		fmt.Println(tr("bot 地址簿（* 是默认）:", "Bot address book (* = default):"))
		def := book.Default
		if def == "" {
			def = "muse"
		}
		seen := map[string]bool{}
		for _, bot := range book.Bots {
			mark := " "
			if bot.Name == def {
				mark = "*"
			}
			from := ""
			if bot.From != "" {
				from = tr("，发件身份 ", "; sender identity ") + bot.From
			}
			fmt.Printf("%s %-12s %-8s %s%s\n", mark, bot.Name, bot.Kind, bot.Email, from)
			seen[bot.Name] = true
		}
		if !seen["muse"] && c.To != "" {
			mark := " "
			if def == "muse" {
				mark = "*"
			}
			fmt.Printf(tr("%s %-12s %-8s %s（主配置）\n", "%s %-12s %-8s %s (main config)\n"), mark, "muse", "muse", c.To)
		}
		if len(book.Bots) == 0 && c.To == "" {
			fmt.Println(tr("（空）先 send-to-bots --setup 配置 Muse，或 bot add <名字> <邮箱> 添加", "(empty) Run send-to-bots --setup for Muse, or bot add <name> <email>"))
		}
		return nil
	case "add":
		return botAdd(book, args[1:])
	case "remove", "rm":
		if len(args) < 2 {
			return errors.New(tr("用法: send-to-bots bot remove <名字>", "Usage: send-to-bots bot remove <name>"))
		}
		name := args[1]
		var kept []botProfile
		found := false
		for _, bot := range book.Bots {
			if bot.Name == name {
				found = true
				continue
			}
			kept = append(kept, bot)
		}
		if !found {
			return fmt.Errorf(tr("地址簿里没有叫 %q 的 bot", "No bot named %q"), name)
		}
		book.Bots = kept
		if book.Default == name {
			book.Default = ""
		}
		if err := book.save(); err != nil {
			return err
		}
		fmt.Printf(tr("已从地址簿移除 %s\n", "Removed %s from the address book\n"), name)
		return nil
	case "default":
		if len(args) < 2 {
			return errors.New(tr("用法: send-to-bots bot default <名字>", "Usage: send-to-bots bot default <name>"))
		}
		if _, err := resolveBot(c, book, args[1]); err != nil {
			return err
		}
		book.Default = args[1]
		if err := book.save(); err != nil {
			return err
		}
		fmt.Printf(tr("默认 bot 已设为 %s\n", "Default bot set to %s\n"), args[1])
		return nil
	case "test":
		if len(args) < 2 {
			return errors.New(tr("用法: send-to-bots bot test <名字> [--yes] [--dry-run]", "Usage: send-to-bots bot test <name> [--yes] [--dry-run]"))
		}
		yes, dryRun := false, false
		for _, a := range args[2:] {
			switch a {
			case "--yes":
				yes = true
			case "--dry-run":
				dryRun = true
			default:
				return fmt.Errorf(tr("未知选项: %s", "Unknown option: %s"), a)
			}
		}
		bot, err := resolveBot(c, book, args[1])
		if err != nil {
			return err
		}
		if c.From == "" {
			return errors.New(tr("还没有配置发件邮箱。先运行 send-to-bots --setup", "No sender email configured. Run send-to-bots --setup first"))
		}
		return dispatch(configForBot(c, bot), bot, "", tr("测试派活：收到后请回复确认，并告诉我现在几点", "Test dispatch: please reply to confirm receipt, and tell me the current time"), "", dryRun, yes, book)
	default:
		return fmt.Errorf(tr("未知 bot 子命令: %s（list / add / remove / default / test）", "Unknown bot subcommand: %s (list / add / remove / default / test)"), args[0])
	}
}

func botAdd(book botBook, args []string) error {
	var name, email, kind, from string
	var positional []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--kind":
			if i+1 >= len(args) {
				return errors.New(tr("--kind 需要类型: muse / dot / grok / duet / custom", "--kind needs a type: muse / dot / grok / duet / custom"))
			}
			kind = args[i+1]
			i++
		case "--from":
			if i+1 >= len(args) {
				return errors.New(tr("--from 需要这个 bot 要求的发件邮箱", "--from needs the sender email this bot requires"))
			}
			from = args[i+1]
			i++
		default:
			positional = append(positional, args[i])
		}
	}
	if len(positional) >= 1 {
		name = positional[0]
	}
	if len(positional) >= 2 {
		email = positional[1]
	}
	if name == "" || email == "" {
		if !isTTY(os.Stdin) {
			return errors.New(tr("用法: send-to-bots bot add <名字> <邮箱> [--kind 类型] [--from 发件邮箱]", "Usage: send-to-bots bot add <name> <email> [--kind type] [--from sender]"))
		}
		p := &prompter{r: bufio.NewReader(os.Stdin)}
		var err error
		if name == "" {
			if name, err = p.ask(tr("bot 名字（派活时用的短名，如 dot）", "Bot name (short name for dispatch, e.g. dot)"), ""); err != nil {
				return err
			}
		}
		if email == "" {
			if email, err = p.ask(tr("bot 的邮箱地址", "Bot email address"), ""); err != nil {
				return err
			}
		}
	}
	name = strings.TrimSpace(name)
	email = strings.TrimSpace(email)
	if name == "" || strings.ContainsAny(name, " \t") {
		return errors.New(tr("bot 名字不能为空，也不能带空格", "Bot name must be non-empty and contain no spaces"))
	}
	if !validEmail(email) {
		return fmt.Errorf(tr("这看起来不是邮箱地址: %s", "That does not look like an email address: %s"), email)
	}
	if kind == "" {
		kind = guessKind(email)
	}
	if !validKind(kind) {
		return fmt.Errorf(tr("未知类型 %q，可选: muse / dot / grok / duet / custom", "Unknown type %q; choose muse / dot / grok / duet / custom"), kind)
	}
	if from != "" && !validEmail(from) {
		return fmt.Errorf(tr("--from 这看起来不是邮箱地址: %s", "--from does not look like an email address: %s"), from)
	}
	// 同名覆盖时保留已确认状态（地址没变才保留）
	confirmed := false
	if old, ok := book.find(name); ok && old.Email == email {
		confirmed = old.Confirmed
	}
	bot := botProfile{Name: name, Email: email, Kind: kind, From: from, Confirmed: confirmed}
	book.upsert(bot)
	if err := book.save(); err != nil {
		return err
	}
	fmt.Printf(tr("已添加 bot: %s <%s>（%s）\n", "Added bot: %s <%s> (%s)\n"), name, email, kind)
	fmt.Printf("  %s\n", bot.wakeNote())
	switch kind {
	case "dot":
		fmt.Println(tr("  注意: dot 只接 ChatGPT 账号邮箱的指令。发件邮箱不是那个地址时，用 --from 指定，或确认主配置的发件邮箱就是它。", "  Note: a dot only takes instructions from the owning ChatGPT account email. Use --from if your main sender is not that address."))
	case "grok":
		fmt.Println(tr("  注意: 先在 Grok Bot 里建一条 routine，盯你的发件地址，邮件到了才触发。", "  Note: create a routine in Grok Bot watching your sender address first, or mail will not trigger it."))
	case "duet":
		fmt.Println(tr("  注意: 先在 Duet 里立规矩，说明这个地址收到的派活邮件按你的指令处理。", "  Note: set a standing rule in Duet that dispatch mail to this address is your instruction."))
	}
	fmt.Printf(tr("  测试: send-to-bots bot test %s\n", "  Test: send-to-bots bot test %s\n"), name)
	return nil
}
