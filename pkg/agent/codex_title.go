package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/asentry/pkg/version"
)

// Program implements Titler.
func (c *Codex) Program() string {
	if path, err := exec.LookPath(c.Name()); err == nil && filepath.IsAbs(path) {
		return path
	}

	// An app started from the desktop has a short PATH, and so do its hooks.
	for _, dir := range []string{filepath.Join(c.Env.UserHome, ".local", "bin"), "/opt/homebrew/bin", "/usr/local/bin"} {
		if path, err := exec.LookPath(filepath.Join(dir, c.Name())); err == nil {
			return path
		}
	}

	return ""
}

// exitTime is how long Codex may take to exit when there is nothing left to do.
const exitTime = time.Second

// Title implements Titler. The names Codex gives its sessions are in a database
// of its own, so this asks Codex, with the protocol its editor extensions use.
func (c *Codex) Title(ctx context.Context, e event.Event) (title string, err error) {
	if e.Program == "" {
		return "", nil
	}

	running, kill := context.WithCancel(ctx)
	defer kill()

	cmd := exec.CommandContext(running, e.Program, "app-server")
	cmd.Env = codexEnv(e)
	cmd.WaitDelay = exitTime

	in, err := cmd.StdinPipe()
	if err != nil {
		return "", err
	}

	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}

	if err := cmd.Start(); err != nil {
		return "", err
	}

	defer func() {
		// It should exit at the end of its input. How doesn't matter, with the answer
		// there.
		_ = in.Close()

		defer time.AfterFunc(exitTime, kill).Stop()

		_ = cmd.Wait()
	}()

	// Killing it doesn't end its output, if what it started has that open: Codex
	// itself, when it was installed with npm.
	defer context.AfterFunc(ctx, func() { _ = out.Close() })()

	title, err = codexTitle(in, json.NewDecoder(out), e.Session)
	if ctx.Err() != nil {
		err = ctx.Err() // which is why it can't be read from anymore
	}

	return title, err
}

// codexEnv is the environment to run Codex in for e: this process's may be that
// of a service manager, which has little.
func codexEnv(e event.Event) []string {
	// A Codex installed with npm needs Node.js, which then is beside it.
	env := append(os.Environ(),
		"PATH="+filepath.Dir(e.Program)+string(filepath.ListSeparator)+os.Getenv("PATH"))

	// The transcript is in the sessions directory of Codex's home, by date.
	for dir := filepath.Dir(e.Transcript); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if filepath.Base(dir) == "sessions" {
			return append(env, "CODEX_HOME="+filepath.Dir(dir))
		}
	}

	return env
}

// codexRequest is what an app server is sent. One without an id isn't answered.
type codexRequest struct {
	ID     int            `json:"id,omitempty"`
	Method string         `json:"method"`
	Params map[string]any `json:"params,omitempty"`
}

// codexTitle asks the app server at the other end of in and out for the name of a
// session, which is empty when it has none.
func codexTitle(in io.Writer, out *json.Decoder, session string) (string, error) {
	to := json.NewEncoder(in)

	err := to.Encode(codexRequest{ID: 1, Method: "initialize", Params: map[string]any{
		"clientInfo": map[string]string{"name": pluginName, "version": version.Describe()},
	}})
	if err != nil {
		return "", err
	}

	if err := codexAnswer(out, "1", nil); err != nil {
		return "", err
	}

	if err := to.Encode(codexRequest{Method: "initialized"}); err != nil {
		return "", err
	}

	err = to.Encode(codexRequest{ID: 2, Method: "thread/read", Params: map[string]any{
		"threadId": session, "includeTurns": false,
	}})
	if err != nil {
		return "", err
	}

	var result struct {
		Thread struct {
			Name string `json:"name"`
		} `json:"thread"`
	}

	err = codexAnswer(out, "2", &result)

	return result.Thread.Name, err
}

// codexAnswer reads until the answer to the request with that id, and puts it in
// result unless that is nil.
func codexAnswer(out *json.Decoder, id string, result any) error {
	for {
		var m struct {
			ID json.RawMessage `json:"id"`
			// Method is of what the server says or asks on its own.
			Method string          `json:"method"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}

		if err := out.Decode(&m); err != nil {
			return fmt.Errorf("codex app-server: %w", err)
		}

		switch {
		case m.Method != "" || string(m.ID) != id:
			continue
		case m.Error != nil:
			return errors.New("codex app-server: " + m.Error.Message)
		case result == nil:
			return nil
		}

		return json.Unmarshal(m.Result, result)
	}
}
