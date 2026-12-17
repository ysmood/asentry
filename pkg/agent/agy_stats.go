package agent

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/ysmood/asentry/pkg/event"
)

// agyModel takes apart a name like gemini-4-neon-high, which has the effort in
// it.
func agyModel(name string) *event.Stats {
	model, effort := name, ""

	if i := strings.LastIndexByte(name, '-'); i > 0 &&
		slices.Contains([]string{"low", "medium", "high", "xhigh", "extra", "max"}, name[i+1:]) {
		model, effort = name[:i], name[i+1:]
	}

	return &event.Stats{Model: model, Effort: effort}
}

// agyStatsLine is a line of agy's transcript, as far as it tells what a turn
// took.
type agyStatsLine struct {
	Type      string    `json:"type"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
	Input     int       `json:"input_tokens"`
	CacheRead int       `json:"cache_read_tokens"`
	Output    int       `json:"output_tokens"`
}

// agyPrompt is what the user wrote in a prompt, to which agy adds texts of its
// own.
func agyPrompt(content string) string {
	if _, asked, ok := strings.Cut(content, "<USER_REQUEST>"); ok {
		content, _, _ = strings.Cut(asked, "</USER_REQUEST>")
	}

	return content
}

// Measure implements Meter.
func (a *Agy) Measure(e *event.Event) error {
	var turns turnLog

	err := eachLine(e.Transcript, func(b []byte) {
		var l agyStatsLine
		if json.Unmarshal(b, &l) != nil || l.CreatedAt.After(e.Time) {
			return
		}

		if l.Type == "USER_INPUT" {
			turns.begin(l.CreatedAt)

			// The names agy gives sessions are in a database of its own.
			if e.SessionName == "" {
				e.SessionName = promptName(agyPrompt(l.Content))
			}
		}

		if l.Input+l.CacheRead+l.Output > 0 {
			u := event.Usage{Calls: 1, Input: l.Input, CacheRead: l.CacheRead, Output: l.Output}
			turns.add(u)

			e.Stats.Context = u.In() + u.Output
		}

		turns.seen(l.CreatedAt)
	})
	if err != nil {
		return err
	}

	turns.finish(e)

	return nil
}
