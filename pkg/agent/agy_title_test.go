package agent_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ysmood/asentry/pkg/event"
)

func TestAgyTitle(t *testing.T) {
	g, a, _ := agy(t)

	data := filepath.Join(a.Env.UserHome, ".gemini", "antigravity-cli")
	g.E(os.MkdirAll(filepath.Join(data, "annotations"), 0o755))

	// Of a session that was long ago, which isn't waited for.
	of := func(session string) event.Event {
		return event.Event{
			Session:    session,
			Transcript: filepath.Join(data, "brain", session, ".system_generated", "logs", "transcript_full.jsonl"),
		}
	}

	title := func(e event.Event) string {
		name, err := a.Title(context.Background(), e)
		g.E(err)

		return name
	}

	keep := func(session, annotations string) {
		g.E(os.WriteFile(filepath.Join(data, "annotations", session+".pbtxt"), []byte(annotations), 0o600))
	}

	// As agy 1.5.32 writes them.
	for annotations, want := range map[string]string{
		`title:"Fix the login"`:                         login,
		`title:"Fix \"caf\\u00e9\" \\\\ in 日本"`:          `Fix "caf\u00e9" \\ in 日本`,
		"pinned: true\ntitle:  \"Fix the login\"\n":     login,
		`tags:"title:\"No\"" title:"Fix the login"`:     login,
		`group:{title:"No"} title:"Fix the login"`:      login,
		`# title:"No"` + "\n" + `title:"Fix the login"`: login,
		``:                    "",
		`pinned:true`:         "",
		`title:"Fix the logi`: "",
		`title:'Fix'`:         "",
		`title:1`:             "",
		`title:`:              "",
	} {
		keep("c1", annotations)
		g.Desc("%s", annotations).Eq(title(of("c1")), want)
	}

	// There is none, or no telling where it would be.
	g.Eq(title(of("c2")), "")
	g.Eq(title(event.Event{Session: "c1", Transcript: filepath.Join(data, "transcript.jsonl")}), "")
	g.Eq(title(event.Event{Session: "c1"}), "")

	// An id comes from outside, and must not lead anywhere.
	keep("c1", `title:"Fix the login"`)

	e := of("c1")
	e.Session = "../annotations/c1"
	g.Eq(title(e), "")
}

// agy names a session a moment after it starts.
func TestAgyTitleLater(t *testing.T) {
	g, a, _ := agy(t)

	data := filepath.Join(a.Env.UserHome, ".gemini", "antigravity-cli")
	file := filepath.Join(data, "annotations", "c1.pbtxt")
	e := event.Event{
		Session: "c1", Time: time.Now(),
		Transcript: filepath.Join(data, "brain", "c1", ".system_generated", "logs", "transcript_full.jsonl"),
	}

	named := make(chan string)

	go func() {
		name, err := a.Title(context.Background(), e)
		g.E(err)

		named <- name
	}()

	g.E(os.MkdirAll(filepath.Dir(file), 0o755))
	g.E(os.WriteFile(file, []byte(`title:"Fix the login"`), 0o600))
	g.Eq(<-named, login)

	// Not for longer than the server runs.
	e.Session = "c2"
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := a.Title(ctx, e)
	g.Is(err, context.Canceled)

	// Nor for long after the event.
	e.Time = time.Now().Add(-time.Minute)
	name, err := a.Title(context.Background(), e)
	g.E(err)
	g.Eq(name, "")
}
