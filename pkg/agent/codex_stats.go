package agent

import (
	"encoding/json"
	"time"

	"github.com/ysmood/asentry/pkg/event"
)

// codexEvent is the type of the lines of Codex's transcript that tell what
// happened.
const codexEvent = "event_msg"

// codexStatsLine is a line of Codex's transcript, as far as it tells what a turn
// took.
type codexStatsLine struct {
	Type      string    `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	Payload   struct {
		Type string `json:"type"`
		// Of turn_context.
		Model  string `json:"model"`
		Effort string `json:"effort"`
		// Of token_count.
		Info *struct {
			Total  codexTokens `json:"total_token_usage"`
			Last   codexTokens `json:"last_token_usage"`
			Window int         `json:"model_context_window"`
		} `json:"info"`
	} `json:"payload"`
}

type codexTokens struct {
	Input      int `json:"input_tokens"`
	Cached     int `json:"cached_input_tokens"`
	CacheWrite int `json:"cache_write_input_tokens"`
	Output     int `json:"output_tokens"`
	Total      int `json:"total_tokens"`
}

// since is what was used after before, both being totals.
func (t codexTokens) since(before codexTokens) event.Usage {
	cached, written := t.Cached-before.Cached, t.CacheWrite-before.CacheWrite

	return event.Usage{
		Calls: 1,
		// Codex counts what was cached as input too.
		Input:     t.Input - before.Input - cached - written,
		CacheRead: cached, CacheWrite: written, Output: t.Output - before.Output,
	}
}

// Measure implements Meter.
func (c *Codex) Measure(e *event.Event) error {
	var (
		turns turnLog
		total codexTokens
	)

	err := eachLine(e.Transcript, func(b []byte) {
		var l codexStatsLine
		if json.Unmarshal(b, &l) != nil || l.Timestamp.After(e.Time) {
			return
		}

		switch {
		case l.Type == "turn_context":
			e.Stats.Model, e.Stats.Effort = l.Payload.Model, l.Payload.Effort
		case l.Type == codexEvent && l.Payload.Type == "task_started":
			turns.begin(l.Timestamp)
		case l.Type == codexEvent && l.Payload.Type == "token_count" && l.Payload.Info != nil:
			info := l.Payload.Info

			// The same count may be told again, with other news.
			if info.Total != total {
				turns.add(info.Total.since(total))
				total = info.Total
			}

			e.Stats.Context, e.Stats.Window = info.Last.Total, info.Window
		}

		turns.seen(l.Timestamp)
	})
	if err != nil {
		return err
	}

	turns.finish(e)

	return nil
}
