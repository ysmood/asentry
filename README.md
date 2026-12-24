# asentry

Watches the AI coding agents on your machine and emails you the events you care about, like a finished
turn or a question waiting for you. It supports Claude Code, Codex, Antigravity CLI (`agy`) and
OpenCode 2.

The subject has the project and the session, such as `[app] Fix the login #1a2b3c4d`, so your mail program
makes one conversation of each session, and another once the session is renamed. The email has what happened
and the agent's whole message, then a link to open the session if it has a page, as one of Claude Code has
that is at claude.ai too, one of agy with Remote Control, and one of OpenCode with its server in the
background. Under that is a smaller line in gray with the rest: the project's directory, the agent, the
model and its effort level, how full its context is, the time and cost of the last turn and of the whole
session, the host and the time.

## Install

```bash
go install github.com/ysmood/asentry@latest
```

Run `asentry completion --help` to enable the shell completion.

## Usage

```bash
asentry setup           # ask how to email you, and set up every agent you have
asentry test            # send a test email
asentry status          # show which agents report, and what they reported last
asentry log --follow    # watch the events as they come, and what becomes of each
asentry service install # start the server at login, see below
asentry skill install   # teach Claude Code to use asentry, see below
asentry remove          # stop reporting, your settings stay
```

Setup asks what should send the emails, a service or a mail server you have an account with, for a key
or a password to it, and for the addresses to send them to and from. To change any of that later, run `asentry setup --email`.

**[Resend](https://resend.com)** needs an [API key](https://resend.com/api-keys). If it has full access,
setup suggests a sender at a domain you have verified. Without such a domain use `onboarding@resend.dev`,
from which Resend only sends to the address of your own account.

**[Amazon SES](https://aws.amazon.com/ses)** needs the access key ID and the secret access key of an IAM
user, and the region you use SES in. Give the user no more rights than these:

```json
{
  "Version": "2012-10-17",
  "Statement": [
    { "Effect": "Allow", "Action": ["ses:SendEmail", "ses:ListEmailIdentities"], "Resource": "*" }
  ]
}
```

`ses:ListEmailIdentities` is only for setup to suggest a sender, and you can leave it out. The sender
must be verified in that region. As long as your account is in the SES sandbox, the recipient must be
too.

**A mail server**, such as the one of your own mail account, needs what a mail program is given to
send with: its name, with the port if that isn't 587, and your user name and password. Some services,
such as Gmail, want an app password made for the program instead of your own. The connection uses TLS
from the start on port 465, and STARTTLS on any other, without which nothing is sent. Only to a server
on the machine itself, like `localhost:25`, is it not encrypted. Most servers send only from your own
address, which setup suggests when that is your user name.

Sessions you start from then on are reported. To set up only some agents, name them, such as
`asentry setup claude codex`. They are `claude`, `codex`, `agy`, and `opencode`.

### Claude Code

Setup adds a plugin to the `skills` directory of each account it finds: `~/.claude`, every
`~/.claude-*`, and `$CLAUDE_CONFIG_DIR`. Claude's settings aren't touched. Run setup again after adding
an account, and name one that is elsewhere with `asentry setup --claude-dir DIR`.

An email has a link to open the session at claude.ai, in a browser or the Claude app, when the session is
there too: one that has [Remote Control](https://code.claude.com/docs/en/remote-control) on, was started
from the desktop app or claude.ai, or runs in the cloud.

### Codex

Setup adds hooks to `~/.codex/hooks.json`, beside any you have there. Codex runs them only once you
approve them: start `codex`, type `/hooks`, and trust the ones that run asentry. Codex records that in
its `config.toml`, with one entry per hook, so setup adds only the hooks your `events` need. Run it
again after changing them. Until you approve them, `asentry status` shows codex as `not approved`.

### Antigravity CLI

Setup adds a plugin, `~/.gemini/config/plugins/asentry`, which `agy` loads by itself. There is no hook
for when it waits for a permission, so that isn't reported.

An email has a link to open the conversation in a browser while an agy runs in the background for
[Remote Control](https://antigravity.google/docs/remote-control/), which `agy remote-control start` has it
do. The browser must be signed in to the same Google account.

### OpenCode

Setup adds a plugin, `~/.config/opencode/plugins/asentry.js`, which OpenCode loads by itself, also
while it is running. A permission that is answered within a second, as with `--auto`, isn't reported.

An email has a link to open the session in OpenCode's web app while its server runs in the background,
as `opencode service start` has it do. The server is at `127.0.0.1` by default, so the link works only in a
browser on the same machine. The browser must be signed in, for which `opencode pair` prints a link.

## Settings

They are in `~/.config/asentry/config.json`, and changes apply to the next event. Keep the file
private, as it has your API key or password: leave the directory out if you sync or publish your `~/.config`.

```json
{
  "provider": "resend",
  "resend_key": "re_...",
  "from": "asentry <asentry@example.org>",
  "to": ["me@example.org"],
  "events": ["done", "failed", "permission", "question", "idle"],
  "agents": { "claude": { "events": ["failed"] } },
  "routes": [{ "dir": "~/work", "to": ["me@work.example.org"] }],
  "include_text": true
}
```

- `provider`: `resend`, `ses`, or `smtp` for a mail server. Instead of `resend_key`, the latter two take:
  `"ses": { "access_key_id": "AKIA...", "secret_access_key": "...", "region": "us-east-1" }`
  `"smtp": { "host": "smtp.example.org", "port": 587, "username": "me@example.org", "password": "..." }`
  A mail server can also have `"security"`, to say that it is `tls`, `starttls` or `none` whatever the port.
- `events`: which events to report. `idle` is Claude Code's reminder that it has been waiting for you,
  which other agents don't have. There are also `start` and `end`.
- `agents`: other events for one agent.
- `routes`: other addresses for some events, see [Routes](#routes).
- `include_text`: whether to send what the agent wrote. When false, an email only says what happened,
  where, the kind of error, and how the session went, and has the agent's name in place of the session's.

## Routes

To hear of some projects at other addresses than the ones you gave setup:

```bash
asentry route add --dir ~/work me@work.example.org
asentry route add --dir '~/repos/*-api' --first api@example.org me@example.org
asentry route list
asentry route remove 2
```

`--dir` takes a pattern for the directory an agent works in, and is for the directories in it too. In
a name `*` stands for any characters, and `**` alone for any number of directories. An event goes to the
addresses of the first route that is for it, in the order of the list, and to `to` when none is.
`asentry test` sends its email where the events of the directory you run it in go.

## Skill

With a skill an agent knows how to use asentry, so you can ask it why an email didn't come, to send the
events of a project to another address, or to report other events:

```bash
asentry skill install                      # for each account of Claude Code
asentry skill install --dir .claude/skills # into another directory of skills
asentry skill                              # print it, for an agent that reads something else
```

It is called `asentry-cli`. Your agents report without it, so setup doesn't install it. Run the command
again after an upgrade. `asentry remove` takes the skill out of Claude Code's accounts, but not out of a
`--dir`.

## Server

The emails are sent by a server in the background, which starts by itself with the first event. It
tries to send an email until that works, however long the service or the network is down, or your settings
are wrong. Only an email that the service rejects as such is dropped. When an email doesn't come, `asentry
status` shows the last problem, and `asentry log` what became of each event.

After a reboot the server starts with the next event. To have it start at login, so that what was
waiting is sent right away, and to have it start again if it crashes:

```bash
asentry service install
```

That is a launchd agent on macOS, a systemd user unit on Linux, and an entry in the registry on
Windows. `asentry service uninstall` takes it out, and `asentry server --stop` stops the server. After
an upgrade the server goes on as the new version by itself.

## Environment variables

| Name | Meaning |
| --- | --- |
| `ASENTRY_HOME` | The directory of asentry, `~/.config/asentry` by default |

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Success |
| 1 | Any other error |
| 2 | Wrong usage |

## Docs

- [Design](docs/DESIGN.md): how it all works, and why.
