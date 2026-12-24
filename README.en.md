# send-to-bots

Dispatch tasks to email-addressable agents from your terminal: `send-to-bots "task"` sends to your Muse, `send-to-bots dot "task"` sends to another agent in your address book (OpenAI dot, Grok Bot, Claude Duet, …). It works by emailing the task to the agent's address; the agent executes asynchronously and replies. No login cookies are exported, and no third-party service is involved.

中文说明见 [README.md](README.md). The interface language follows your system language; override with `--lang zh|en` or `SEND_TO_BOTS_LANG=en`.

## Before you start, confirm three things

1. Muse Mail is enabled and you know your Muse's email address (like `xxx@muse.ai`).
2. Your sender address is verified in Muse Mail settings. Use the exact verified address; aliases such as `you+tag@gmail.com` may not count.
3. Your sender mailbox can send via SMTP, and you have an app password ready (for Gmail, create one at https://myaccount.google.com/apppasswords after enabling two-step verification).

## Install

Download the archive for your chip, unpack it, then:

```sh
./send-to-bots --install
```

It installs itself to `~/bin/send-to-bots` — that one command only. Config lives in `~/.config/send-to-bots`. If `~/bin` is not on your PATH, it tells you which line to add to `~/.zshrc` (zsh) or `~/.bashrc` (bash).

If macOS says the developer cannot be verified (the binary is unsigned), run once:

```sh
xattr -dr com.apple.quarantine ./send-to-bots
```

## Setup and usage

The first run of `send-to-bots` enters setup automatically: sender email, your Muse's email, and the SMTP server/port guessed from the email domain (Gmail, QQ, 163, 126, Outlook, iCloud, Yahoo are recognized). The password goes into the macOS Keychain, never into a file. Setup ends by offering a test dispatch to confirm the whole path works.

Then dispatch:

```sh
send-to-bots "Check tomorrow's weather in Beijing"
send-to-bots -s "Blog ideas" "Five post ideas about AI tinkering"
send-to-bots --topic blog "Five ideas"
send-to-bots --edit
echo "task" | send-to-bots
send-to-bots < task.txt
```

One line is enough for small tasks. For bigger ones, `--edit` (or `-e`) opens your editor with a five-part template — Result, Basis, Boundaries, Delivery, Acceptance. Fill what you can; empty sections are stripped, and saving an all-empty template cancels. A sentence on the command line prefills the Result section. The editor is `$VISUAL`/`$EDITOR`, default `vi`.

`--topic name` prefixes the subject with `[name]` and adds a routing line to the body, so Muse handles it in the matching side chat. A successful send echoes the recipient, subject, and body line count so you can verify nothing went to the wrong address.

Other commands: `--setup` to reconfigure, `--config` to view config, `--dry-run` to print instead of sending, `--help` for the full reference. Separate a task starting with `-` using `--`.

## Dispatching to other agents (bot address book)

```sh
send-to-bots bot add dot xxx@dotmail.com
send-to-bots bot add grok xxx@mail.grokbot.com
send-to-bots bot add duet xxx@agentmail.to --kind duet
send-to-bots bot list
send-to-bots bot test dot
send-to-bots dot "task"               # or send-to-bots --bot dot "task"
send-to-bots bot default dot          # bare send-to-bots now goes to dot
```

The type is guessed from the email domain; override with `--kind muse|dot|grok|duet|custom`. Subject lines and the receipt's expectation note are generated per type. The first real send to a bot asks for confirmation, so a typo'd address does not get your task; `--yes` skips it.

Agents take tasks differently — check before relying on one:

- **Muse** (`@muse.ai`): takes tasks natively, but only from the sender address verified in Muse Mail.
- **OpenAI dot** (`@dotmail.com`): only takes instructions from the owning ChatGPT account's email. If your main sender is not that address, add the bot with `--from account-email` (SMTP and Keychain password follow that identity).
- **Grok Bot** (`@mail.grokbot.com`): new mail does not wake the Bot. Create a routine in Grok Bot watching your sender address first; routine replies wait as drafts for your approval.
- **Claude Duet**: no native address. Give it one via a third-party agent mailbox such as AgentMail, and set a standing rule in Duet that mail to that address is your instruction; it checks mail every few hours.

The command is uniformly `send-to-bots`, avoiding a clash with Muse Code's `muse`.

## Notes

- Dispatch is asynchronous: results come back by email reply or in Muse chat, not as immediate terminal output.
- Sending is always encrypted: port 465 uses direct TLS, other ports must upgrade via STARTTLS, and a server without TLS is refused — your password is never sent in plaintext.
- Config is at `~/.config/send-to-bots/config`, the address book at `bots.json` beside it (both mode 600); the SMTP password lives only in the macOS Keychain (service `send-to-bots`).
- Environment variables override config temporarily: `SEND_TO_BOTS_FROM`, `SEND_TO_BOTS_TO`, `SEND_TO_BOTS_SMTP_HOST`, `SEND_TO_BOTS_SMTP_PORT`, `SEND_TO_BOTS_SMTP_USER`. Interface language: `SEND_TO_BOTS_LANG=zh|en` or `--lang`.
- Source is `main.go`, `bots.go`, and `i18n.go`, Go standard library only. Build it yourself: `go build -o send-to-bots .`; `./build.sh` builds the macOS archives (Intel + Apple silicon).
