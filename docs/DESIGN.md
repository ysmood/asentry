# Design

How asentry works and why. For using it, see the [README](../README.md).

## Goals

- Email you when an AI coding agent on your machine finishes, fails, or waits for you.
- Never get in an agent's way: not slow it down, not change what it does, not break it.
- Leave the agents' own settings files alone.
- No event is lost, however long the network is down.

Not goals: acting on agents from an email, chat services, a terminal UI.

## From an agent to your inbox

```
Claude Code hook ─┐
Codex hook ───────┼─> asentry hook AGENT ──> queue ──> asentry server ──> Resend, SES or a mail server
agy hook ─────────┤   parse, select, queue   a file    one at a time,
OpenCode plugin ──┘                          per event  until it works
```

Every agent can run a command when something happens, or load a plugin that does. So asentry is told
of events rather than looking for them: it doesn't read screens, which only the terminal the agent
runs in can, and it doesn't watch transcripts, whose formats are internal. It only looks into one for
what the event itself doesn't tell.

### The hook

An agent runs `asentry hook AGENT` with the event as JSON on its standard input, and waits for it. An
agent takes a hook's output as instructions, and its failure as an objection to what it was about to
do. So the hook:

- always exits with 0, also after a panic, which would otherwise exit with 2, how a hook forbids
  something;
- prints nothing, or `{}` for agy, which wants JSON;
- never waits for the network: it writes the event to the queue, has the server started if none runs,
  and leaves;
- says what went wrong only in the log.

It turns the agent's payload into an `event.Event`, which is the same for every agent, and drops it if
you didn't select its kind. Selecting happens here, not in the agents, so a change in `config.json`
applies to the next event without setting up anything again. [Codex](#codex) is the exception.

Claude Code can tell of one wait twice, as a question and about six seconds later as a permission. So
a second event that a session waits for you, within 10 seconds of the first, is dropped.

### The queue and the server

The queue is a directory, `~/.config/asentry/queue`, with a file per event, named by the time, so
listing it gives the order. A file is written under another name first, so nobody reads half of one.

`asentry server` sends what is in it, oldest first. A file is removed once its email is sent, and not
before, so nothing is lost when the server or the machine goes down. The server looks at the directory
twice a second: there is no socket to set up, and a hook that finds the server running has nothing more
to do.

| The service's answer | What happens |
| --- | --- |
| Too many requests | Try again after as long as it asks |
| Refuses the key, the sender or the recipient | Try again, forever |
| Unreachable, a server error, or anything else | Try again, forever |
| Rejects the email as such | Drop the event, so it doesn't hold up the ones behind it |

The pause between tries doubles from a second to five minutes. It ends early when another event comes,
as the network may be back, and when `config.json` changes, as you may have fixed it: the server reads
the settings anew for every email. The same failure is logged once, not for every try.

An email can come long after its event, so it says when that was. If an answer gets lost, asentry sends
the email again. Resend is given the name of its file in the queue as an idempotency key, so within a
day it knows the email and doesn't. SES and mail servers have nothing like that, so then the email
arrives twice, which is better than not at all. To a mail server both have the same `Message-ID`, by which
some tell.

### Who starts the server

Any hook that finds no server has one started. It isn't a child of the hook, though, but of the
system's service manager: a process keeps belonging to the app it was started in however it detaches.
macOS kills all of an app's processes when the app is force quit, and can show an app that quit as
running for as long as one of them lives. On Linux a whole cgroup can be killed when memory runs out. So
launchd is given a job to run, from `~/.config/asentry/server.plist`, and systemd a transient unit.
Where there is neither, asentry starts the server itself. This is adapted from
[tm](https://github.com/ysmood/tm), which had to find it out.

`asentry service install` has the service manager start the server at login too, and again when it
crashes. It isn't done by `asentry setup`, as a program that starts by itself is yours to decide on.

There is one server for a home, which holds a lock for as long as it runs. Spare ones, as when several
events come at once, find it taken and exit. The server is asked to stop with a file, which works the
same on every system. When its program is replaced by another, as by an upgrade, it runs that in its
place.

### The email

The subject is `[project] session #id`: the name of the project's directory, the name of the session, and the
last 8 characters of the session's id. It is no other session's, as mail programs make a conversation of
emails with the same subject. The id keeps apart sessions of the same name, also in different projects: Gmail
seems to take no notice of what is in brackets, and would make one conversation of `[app] Done` and `[web]
Done`. It is the end of the id, as the start of Codex's is the time. What happened is the first thing in the
body, which mail programs show beside the subject.

| | The name of a session |
| --- | --- |
| Claude Code | The one you gave it, from its `custom-title.json` or the transcript, or else the one Claude Code did, from the transcript |
| Codex | Its title, which Codex is asked for, or else the first line of the first prompt |
| agy | Its title, from the file agy keeps it in, or else the first line of the first prompt |
| OpenCode | Its title, from the plugin |

Claude Code's is the first line of the first prompt too when it has no other. Where there is nothing to go by,
as before the first prompt, it is the agent's name.

A name can change, as when you rename the session. An email has the one the session has when it is sent, so
the conversation in the mail program ends there and another begins. Only an email that is tried again keeps
the name it had, as Resend refuses another email with the same id.

Claude Code notes the name you give a session in `<session>/custom-title.json` beside its transcript, whose
format isn't documented, and mostly in the transcript too. A session renamed at claude.ai gets the name from
there while it runs. One that missed it has the new name only at claude.ai, and `claude agents --json` doesn't
know it either, so the emails have the old name until the session is renamed again.

Codex keeps its titles in a database whose format isn't documented. So the server asks `codex app-server`
with `thread/read`, once per email, as Codex's editor extensions do. That runs Codex, which the server may
not find with the little a service manager gives it as `PATH`, so the hook notes where it is.

agy keeps a session's title in a file of its own, `annotations/<id>.pbtxt` beside its `brain`, whose format
isn't documented either. It asks a model for the title when the first prompt is sent, which is when the
session starts for its hooks, so the server waits for the file until 3 seconds after the event. A session
run with `--print` never gets one.

OpenCode asks a model for the title too, and a short first turn ends before it has one. So the plugin also
passes on when a session is renamed, and the hook notes the name in `~/.config/asentry/names`, where it stays
for 30 days. The server takes it from there when it is newer than the event, and waits for it until 5 seconds
after the event when the session has no name yet. An OpenCode that exits with the turn, as `opencode run
--standalone` does, never gets a title.

The body is the agent's Markdown as HTML, and as it is for mail programs that show only text, followed
by one gray line in smaller type with the project, the agent, how the session went, the host and the time, and a link to
asentry. Above the line is a link to the session's page when it has one (see [Claude Code](#claude-code)).
It is one line because it is seldom what the email is read for, and Gmail has nothing to fold it with: not
`<details>`, nor what Gmail hides of a reply. What went wrong, the error of a failed turn, is above both,
as it is part of what happened. An agent may write what a web page told it to, so HTML in it is left out,
and an image becomes a link: a mail program would fetch the image by itself, which can be used to give
something away.

### Who gets it

The addresses of setup, unless a route in the settings is for the event: `routes` is a list, and the first
route an event passes all filters of has it. The first, as a mail filter does it, since which of two routes
is the more particular can't be told once there is more than one kind of filter. For now there is one, the
directory the agent works in, as a pattern that is also for what is in the directory: an agent started in
`app/cmd` works on `app`.

The server decides that when it sends, with the settings as they are then, like everything else in them. So
an event that waits out an outage goes where the routes say afterwards.

### The services

Resend and Amazon SES need no mail server or password of yours, only a key, and take an email with a
single HTTP request. What asentry wants of one is in `pkg/mailer`: send an email, list what the user may
send from, and tell apart a failure that may pass, one the user has to see to, and an email that is
hopeless.

AWS wants requests signed. `pkg/ses` does that itself, in some fifty lines, as AWS's SDK would be most of
the program. Its tests compare the signatures with those of AWS's test suite and of the SDK.

A mail server of the user's own, with SMTP, is for who has a mail account and wants no other service
(`pkg/smtp`). It is a password in the settings instead of a key that can only send, which is why it isn't
the first choice. The password is only ever sent encrypted, to a server whose certificate holds: with TLS
from the start on port 465 and STARTTLS elsewhere, and if a server doesn't offer that, nothing is sent, as
someone on the way could have made it seem so. The exception is a server on the machine itself, which
nothing leaves. A mail server answers in codes: one from 400 may pass, one from 500 won't, which is the
user's to see to when it is about who they are or the sender, and the email's fault otherwise. It can't
tell what the user may send from, but most take the address that is the user name.

### How the session went

The line has the model and its effort, how full its context is, and the time and cost of the last turn and
of the whole session. The tokens and model calls are counted too, but not shown, to keep it a line. A turn
begins with a prompt, and the time of a session is that of its turns, without the hours between them. The time an agent waits for you in a
turn does count, as none of them tells it apart.

| | Where it is from | What is missing |
| --- | --- | --- |
| Claude Code | The transcript, and those of the session's subagents. The hook tells the effort and the size of the context | |
| Codex | The transcript | Its subagents |
| agy | The transcript. The effort is the end of the model's name | The size of the context, its subagents |
| OpenCode | The plugin adds up the turn's events, and gets the session's totals from OpenCode, with the cost | The size of the context, the session's time and calls |

A transcript can be long, so it isn't read by the hook but by the server, once, and only up to the
time of the event. What it found is kept in the queue: an email that is tried again must be the same,
or Resend wouldn't know it.

The formats of the transcripts aren't documented. If one changes, emails come with less in this
line.

## Events

| Event | Claude Code | Codex | agy | OpenCode |
| --- | --- | --- | --- | --- |
| `done` | `Stop` | `Stop` | `Stop` | `session.execution.succeeded` |
| `failed` | `StopFailure` | `PostModelRequest`, see [below](#codex) | `Stop` with an error or a limit | `session.execution.failed` |
| `permission` | `Notification` of a `permission_prompt` | `PermissionRequest` | | `permission.asked` |
| `question` | `PreToolUse` of `AskUserQuestion` and `ExitPlanMode` | `PreToolUse` of `request_user_input` | `PreToolUse` of `ask_question` | `form.created` |
| `idle` | `Notification` of an `idle_prompt` | | | |
| `start` | `SessionStart` | `SessionStart` | `SessionStart` | `session.created` |
| `end` | `SessionEnd` | `SessionEnd` | | |

A subagent that finishes isn't `done`: its parent goes on. One that waits for you is reported, as it
holds up everything. A turn you stopped yourself isn't reported.

## The agents

`asentry setup` only adds files of its own, and names its own path in them, as an agent started from
a GUI may not have asentry on its `PATH`. It refuses to replace a file that isn't asentry's, and
`asentry remove` takes out only what is.

### Claude Code

Claude Code loads every plugin it finds in the `skills` directory of its config directory, without an
entry in `settings.json`. The plugin is in `~/.config/asentry/claude-plugin`, and each account's config
directory has a symlink to it, so there is one copy to bring up to date. Where symlinks can't be made,
as on Windows without developer mode, it is copied.

Accounts are told apart by `CLAUDE_CONFIG_DIR`. A hook's payload has the path of the transcript, which
is in the account's directory, so a message can say which account it is from when there are several.

A session that is at claude.ai too has a page there, `https://claude.ai/code/session_...`, which an email
links to. Claude Code tells a hook the id in `CLAUDE_CODE_BRIDGE_SESSION_ID` when Remote Control is on, and
in `CLAUDE_CODE_REMOTE_SESSION_ID` in the cloud. It doesn't tell the hooks of a session started from its
app. For those the id is in the note Claude Code keeps of each session that runs, `sessions/<pid>.json` in
its config directory, whose format isn't documented. The note is gone when the session ends, so the hook
reads it, not the server. Codex has no page that asentry knows the address of.

### Codex

Codex reads hooks from `~/.codex/hooks.json`, where you may have your own. asentry's are put after
them, and what is there keeps its order, its fields and its place: Codex knows a hook you approved by
its place in the file. The file as it was is kept in `~/.config/asentry/backups`.

Codex runs a hook only once you approved it, and records each approval in `config.toml`. To keep that
short, asentry installs only the hooks that the selected events take. That is why a change of events
needs another `asentry setup` for Codex. These were the alternatives:

- A Codex plugin adds two sections to `config.toml`, and its hooks have to be approved all the same.
- `/etc/codex/hooks.json` is for the whole system. By Codex's documentation its hooks need no
  approval, but it takes `sudo` to write.

**Failed turns.** Codex has no hook for a turn that failed. `PostModelRequest` tells of each failed
attempt, also of those Codex recovers from by trying again, and `Stop` doesn't come after a failure.
What settles it is the transcript: the line that ends a turn has an error only if the turn failed. So
the first failed attempt of a turn is recorded in `~/.config/asentry/turns`, and a detached `asentry
__settle` looks at the transcript until the turn ends. An attempt that succeeds removes the record,
which ends the wait.

### Antigravity CLI

`agy` loads every plugin in `~/.gemini/config/plugins` by itself. Antigravity's desktop app and IDE use
the same directory, so events are told apart by the path of the transcript, and only those of the CLI
are reported.

A hook isn't given what the agent said last, so that is read from the transcript. Its format isn't
documented: if it changes, the messages come without the text.

With Remote Control a conversation has a page, `https://antigravity.google.com/r/<instance>?p=c%2F<id>`,
where the instance is the agy that the browser reaches. An email links to the one that runs in the
background, the daemon of `agy remote-control start`, as it is there for as long as the machine is on. An
agy in a terminal with `--remote-control` is an instance of its own, but tells no one as what. The address
is documented, and how to find the daemon's instance isn't: `daemon/cli-server.json` in agy's data has the
daemon's process and its log, and the log names the instance. If that changes, the emails come without the
link.

### OpenCode

OpenCode 2 has no hooks that run a command, so [a plugin](../pkg/agent/opencode.js) listens to its
events and runs `asentry hook opencode` with them. It loads every file in `~/.config/opencode/plugins`
by itself, also into a server that is running.

OpenCode runs a copy of the plugin for every directory it has open, and gives each the events of all
of them. So each looks up the session an event is about, and passes it on only if it is in its own
directory.

A permission or a form is passed on after a second, unless it was answered by then, as `--auto` does.

The server that OpenCode runs in the background has a web app, which opens a session at `/?session=<id>`. The
server notes its process and its address in `service.json` in OpenCode's state directory,
`~/.local/state/opencode`, so an email has the link while that process runs. Neither the note nor the address
is documented: if they change, the emails come without the link, or it opens only the app. A server started
by hand with `opencode serve` leaves no note. The note has the server's password too, which asentry leaves
there: the browser has to be signed in by itself. Such a link is the only kind that may be `http`, and only
to this machine or a private address.

### The skill

`asentry skill` prints [a skill](../pkg/skill/SKILL.md) that teaches an agent to use asentry, and `asentry
skill install` writes it for Claude Code. It is part of the binary, so it describes the commands that asentry
has. For their details it sends the agent to `--help`, which leaves less to be out of date.

It isn't part of `asentry setup` or the plugin: the description of a skill is in the context of every
session, and asentry is to change nothing about an agent unless you ask for it. It is called `asentry-cli`,
as `skills/asentry` is the plugin. A comment in the file marks it as asentry's, by which `install` and
`asentry remove` leave alone one that isn't.

An agent may be told to do something by a web page, and an email has what agents wrote. So the skill has it
change routes only when you ask, with addresses only from you. It also keeps the agent from reading the whole
of `config.json`, which has the key. These are instructions, not a barrier: an agent that can run commands can
do what you can.

## Privacy

The key to the service is a secret: whoever has it can send emails as you. It is kept in `config.json`,
which only you can read, isn't shown as you type it, and no error or log line repeats it.

The log has what happened, in which directory, and what became of it, but nothing an agent wrote. The
queue does have that, until the event is sent. With `include_text` off it is dropped before the event
is queued, so it is neither stored nor sent. Nor is the name of the session, as it tells of what you asked. Else that is kept for a while, see
[above](#the-email).

## Testing

The end-to-end tests in `pkg/app` run the real binary against a local server that stands in for
Resend and SES, and a mail server of their own (`pkg/smtp/smtptest`). The payloads in the tests follow what the real programs sent when asentry was tried with
them: Claude Code 2.1.349, Codex 0.177.4, agy 1.5.32 and OpenCode 2.6.0. Those of Claude Code's
permissions, questions and idling, and of agy's failures, follow the documentation instead.

The OpenCode plugin runs under Node.js in its test, with two copies given the same events.
