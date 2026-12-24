# send-to-bots

在终端里给有邮箱的 agent 派活：`send-to-bots "任务内容"` 发给你的 Muse，`send-to-bots dot "任务内容"` 发给地址簿里的其他 agent（OpenAI dot、Grok Bot、Claude Duet 等）。原理是把任务发到 agent 的邮箱，它异步执行后回复。不需要导出任何登录 cookie，不依赖第三方服务。

English: [README.en.md](README.en.md)。界面语言默认跟随系统语言，可用 `--lang zh|en` 或 `SEND_TO_BOTS_LANG` 指定。

## 用之前确认三件事

1. 已开通 Muse Mail，知道你 Muse 的邮箱（形如 `xxx@muse.ai`）。
2. 已在 Muse Mail 设置里验证你的发件邮箱（用确切地址，别名如 `you+tag@gmail.com` 不一定算数）。
3. 发件邮箱能用 SMTP 发信，准备好应用专用密码/授权码（Gmail 在 https://myaccount.google.com/apppasswords 生成，需要先开两步验证）。

## 安装

下载对应芯片的压缩包，解开后：

```sh
./send-to-bots --install
```

它会把自己装到 `~/bin/send-to-bots`，就这一个命令。配置目录是 `~/.config/send-to-bots`。如果 `~/bin` 不在 PATH 里，它会告诉你在 `~/.zshrc`（zsh）或 `~/.bashrc`（bash）里加哪一行。

如果 macOS 提示「无法验证开发者」打不开（这个二进制没有 Apple 签名），运行一次：

```sh
xattr -dr com.apple.quarantine ./send-to-bots
```

## 配置与使用

第一次运行 `send-to-bots` 会自动进入配置：填发件邮箱、Muse 的邮箱，SMTP 服务器和端口会按邮箱域名自动猜（Gmail、QQ、163、126、Outlook、iCloud、Yahoo 都认），密码存进 macOS 钥匙串，不写进任何文件。配置最后会问要不要发一封测试派活，确认整条链路通。

之后派活：

```sh
send-to-bots "帮我查一下明天北京的天气"
send-to-bots -s "博客选题" "围绕 AI 折腾想 5 个选题"
send-to-bots --topic 博客 "想 5 个选题"
send-to-bots --edit
echo "任务内容" | send-to-bots
send-to-bots < 任务.txt
```

小活一句话就行。大活用 `--edit`（或 `-e`）打开编辑器填五件套模板——结果、依据、边界、交付、验收，填多少算多少，空段落自动去掉，全空保存等于取消；命令行带的一句话会预填到「结果」。编辑器用 `$VISUAL`/`$EDITOR`，缺省 `vi`。

`--topic 主题` 给邮件主题加 `[主题]` 前缀、正文首行带路由说明，Muse 会把活路由到对应主题的旁聊处理。发送成功后回显收件地址、主题和正文行数，方便当场核对没发错邮箱。

其他命令：`--setup` 重新配置，`--config` 查看配置，`--dry-run` 只打印不真发，`--help` 完整说明。任务内容以 `-` 开头时用 `--` 分隔。

## 给其他 agent 派活（bot 地址簿）

```sh
send-to-bots bot add dot xxx@dotmail.com
send-to-bots bot add grok xxx@mail.grokbot.com
send-to-bots bot add duet xxx@agentmail.to --kind duet
send-to-bots bot list
send-to-bots bot test dot
send-to-bots dot "任务内容"           # 或 send-to-bots --bot dot "任务内容"
send-to-bots bot default dot          # 之后不带 --bot 就发给 dot
```

添加时类型按邮箱域名自动猜，猜不准用 `--kind muse|dot|grok|duet|custom` 指定。发送主题和回执预期按类型生成。首次给某个 bot 真发会先确认一次，防地址写错派错人，`--yes` 可跳过。

各家接活方式不同，用之前确认：

- **Muse**（`@muse.ai`）：原生接活，但只认 Muse Mail 里验证过的发件地址。
- **OpenAI dot**（`@dotmail.com`）：只接拥有它的 ChatGPT 账号邮箱发来的指令。发件邮箱不是那个地址时，添加时用 `--from 账号邮箱` 指定发件身份（SMTP 和钥匙串密码按该身份走）。
- **Grok Bot**（`@mail.grokbot.com`）：新邮件不会叫醒 Bot，必须先在 Grok Bot 里建一条 routine 盯你的发件地址；routine 的回复停在草稿等你批准。
- **Claude Duet**：没有原生地址，要先用 AgentMail 等第三方 agent 邮箱给它一个地址，并在 Duet 里立好「此地址来信是我的派活」的规矩；它几小时查一次邮箱。

命令名统一 `send-to-bots`，避免和 Muse Code 的 `muse` 冲突。

## 说明

- 这是异步派活：结果以邮件回复或在 Muse 聊天里汇报，不会像终端命令那样立刻返回输出。
- 发信强制加密：465 端口直连 TLS，其他端口必须先 STARTTLS，服务器不支持就拒绝发送，不会明文发密码。
- 配置存在 `~/.config/send-to-bots/config`，bot 地址簿在同目录 `bots.json`（都是权限 600），SMTP 密码只存在 macOS 钥匙串（服务名 `send-to-bots`）。
- 也可以用环境变量临时覆盖：`SEND_TO_BOTS_FROM`、`SEND_TO_BOTS_TO`、`SEND_TO_BOTS_SMTP_HOST`、`SEND_TO_BOTS_SMTP_PORT`、`SEND_TO_BOTS_SMTP_USER`。
- 源码只有 `main.go`、`bots.go` 和 `i18n.go`，只用 Go 标准库。自己构建：`go build -o send-to-bots .`；打 macOS 通用二进制（Intel + Apple 芯片）运行 `./build.sh`。
