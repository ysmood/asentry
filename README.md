# asentry

Watches the AI coding agents on your machine and emails you the events you care about, like a finished
turn or a question waiting for you. It supports Claude Code, Codex, Antigravity CLI (`agy`) and
OpenCode 2.

The subject has the project and what happened in one line, such as
`[app] Fixed the race in lock.go, and all tests pass now.`. The email has the agent's whole message, and
how the session went: the model, its effort level, how full its context is, and the time and tokens that
the last turn and the whole session took.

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
asentry remove          # stop reporting, your settings stay
```

The emails are sent with [Resend](https://resend.com). Setup asks for:

- An [API key](https://resend.com/api-keys) of yours.
- The address to send the emails to.
- The address to send them from. If the key has full access, setup suggests one at a domain you have
  verified with Resend. Without such a domain use `onboarding@resend.dev`, from which Resend only sends
  to the address of your own account.

Sessions you start from then on are reported. To set up only some agents, name them, such as
`asentry setup claude codex`. They are `claude`, `codex`, `agy`, and `opencode`.

### Claude Code

Setup adds a plugin to the `skills` directory of each account it finds: `~/.claude`, every
`~/.claude-*`, and `$CLAUDE_CONFIG_DIR`. Claude's settings aren't touched. Run setup again after adding
an account, and name one that is elsewhere with `asentry setup --claude-dir DIR`.

### Codex

Setup adds hooks to `~/.codex/hooks.json`, beside any you have there. Codex runs them only once you
approve them: start `codex`, type `/hooks`, and trust the ones that run asentry. Codex records that in
its `config.toml`, with one entry per hook, so setup adds only the hooks your `events` need. Run it
again after changing them. Until you approve them, `asentry status` shows codex as `not approved`.

### Antigravity CLI

Setup adds a plugin, `~/.gemini/config/plugins/asentry`, which `agy` loads by itself. There is no hook
for when it waits for a permission, so that isn't reported.

### OpenCode

Setup adds a plugin, `~/.config/opencode/plugins/asentry.js`, which OpenCode loads by itself, also
while it is running. A permission that is answered within a second, as with `--auto`, isn't reported.

## Settings

They are in `~/.config/asentry/config.json`, and changes apply to the next event. Keep the file
private, as it has your API key: leave the directory out if you sync or publish your `~/.config`.

```json
{
  "resend_key": "re_...",
  "from": "asentry <asentry@example.org>",
  "to": ["me@example.org"],
  "events": ["done", "failed", "permission", "question", "idle"],
  "agents": { "claude": { "events": ["failed"] } },
  "include_text": true
}
```

- `events`: which events to report. `idle` is Claude Code's reminder that it has been waiting for you,
  which other agents don't have. There are also `start` and `end`.
- `agents`: other events for one agent.
- `include_text`: whether to send what the agent wrote. When false, an email only says what happened,
  where, the kind of error, and how the session went.

## Server

The emails are sent by a server in the background, which starts by itself with the first event. It
tries to send an email until that works, however long Resend or the network is down, or your settings
are wrong. Only an email that Resend rejects as such is dropped. When an email doesn't come, `asentry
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
