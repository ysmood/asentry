# Agent instructions

Guidance for AI coding agents working in this repo.

## Testing

Use [got](github.com/ysmood/got) for testing.

```bash
go test ./...
```

`pkg/app` drives the real binary as an agent and a user do, against a local server that stands in
for Resend and SES, and a mail server from `pkg/smtp/smtptest`. Build those tests on the harness in `pkg/app/harness_test.go` (`setup`, `env`): it builds
the binary once and gives each test a home of its own. Two rules keep the suite fast and non-flaky:
never mutate this process's environment (it forbids parallel tests; hand it to children through their
own env), and wait for what asentry did (`env.next`, `env.waitLog`) rather than on a timer.

## Hooks

An agent takes a hook's output as instructions and its failure as an objection. `asentry hook` must
print nothing, exit with 0 whatever happens, and never wait for the network: it queues the event and
leaves sending it to `asentry server`. What goes wrong goes to the log.

## The server

A test must not leave anything with the service manager of whoever runs it, or get to their own server:
the harness sets `ASENTRY_DIRECT_SERVER`, and so must you when you try something by hand, or use another
`HOME` and `asentry remove` after. An event leaves the queue only when its email is sent or rejected.

Codex tells of each failed attempt but not when it gives up, so whether a turn failed is found out in
the background, from its transcript (`pkg/settle`).

OpenCode loads a copy of `pkg/agent/opencode.js` for every directory it has open, and gives each all the
events. The plugin decides only what needs OpenCode for that; what to make of an event is for Go.

The keys of Resend and AWS, and the password of a mail server, are secrets. Keep them out of errors, logs and test output.

## Linting

```bash
go run github.com/ysmood/golangci-lint@latest -v 2.15.0
```

It will use golangci-lint v2.15.0 to lint the project.

## Session stats

They are read from the agents' transcripts, whose formats aren't documented (`Measure` in `pkg/agent`,
with samples in `testdata/transcripts`). Read them in the server, never in the hook, and treat what
isn't there as unknown: an email without stats is better than none.

## Emails

What an agent writes may be what a web page told it to. An email must not run or fetch anything
because of it, and a subject must stay one line (`pkg/email`).

## Sample data

Never use anything from the machine you work on in code, tests, docs or commit messages: no names of
accounts, projects, models, hosts or paths found there. Make up neutral ones, such as `claude-work` and
`/repos/app`.
