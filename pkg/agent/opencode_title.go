package agent

import (
	"context"
	"encoding/json"
	"time"

	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/asentry/pkg/names"
)

// openCodeTitleWait is how long after an event OpenCode may take to name its
// session, which it asks a model to do when the first prompt is sent. A short
// turn ends before that.
const openCodeTitleWait = 5 * time.Second

// Renamed implements Renamer.
func (o *OpenCode) Renamed(payload []byte) bool {
	var p struct {
		Type string `json:"type"`
	}

	return json.Unmarshal(payload, &p) == nil && p.Type == "session.renamed"
}

// Title implements Titler. An event has the name its session had then, so this is
// the one the plugin told of since. Only a session without any is waited for. An
// OpenCode that exits after the first turn may never name it.
func (o *OpenCode) Title(ctx context.Context, e event.Event) (string, error) {
	told := names.Names{Paths: o.Env.Paths}

	since := func() (string, error) {
		name, at, err := told.Get(e)
		if e.SessionName != "" && !at.After(e.Time) {
			name = e.SessionName
		}

		return name, err
	}

	return awaitTitle(ctx, e.Time.Add(openCodeTitleWait), since)
}
