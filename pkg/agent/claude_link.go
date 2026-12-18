package agent

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
)

// claudeWeb is where the sessions of Claude Code are that a browser or the Claude
// app can open.
const claudeWeb = "https://claude.ai/code/session_"

// claudeWebID is what Claude Code calls a session there: session_ and its id, or
// in a session that runs in the cloud, cse_ and its id.
var claudeWebID = regexp.MustCompile(`^(?:session|cse)_([A-Za-z0-9]+)$`)

// maxSessionFiles and sessionFileSize bound what a hook reads to find a link: a
// file is a few hundred bytes, and there is one for each Claude Code that runs.
const (
	maxSessionFiles = 200
	sessionFileSize = 64 << 10
)

// page is where the session can be opened: at claude.ai, when it is connected to
// it, as one is that was started there or in the desktop app, or has Remote
// Control on. Empty for any other.
func (c *Claude) page(session, transcript string) string {
	id := c.Env.ClaudeWeb
	if id == "" {
		id = claudeBridge(session, transcript)
	}

	if m := claudeWebID.FindStringSubmatch(id); m != nil {
		return claudeWeb + m[1]
	}

	return ""
}

// claudeBridge is the id at claude.ai of a session that runs, which Claude Code
// notes in a file of its process, sessions/<pid>.json in its config directory:
// the hooks of a session started from the app aren't told it. The file is gone
// when the session ends, and its format isn't documented.
func claudeBridge(session, transcript string) string {
	projects := filepath.Dir(filepath.Dir(transcript))
	if session == "" || transcript == "" || filepath.Base(projects) != "projects" {
		return ""
	}

	files, _ := filepath.Glob(filepath.Join(filepath.Dir(projects), "sessions", "*.json"))

	for _, file := range files[:min(len(files), maxSessionFiles)] {
		//nolint:tagliatelle // its names are Claude Code's
		var s struct {
			SessionID string `json:"sessionId"`
			Bridge    string `json:"bridgeSessionId"`
		}

		if json.Unmarshal(head(file, sessionFileSize), &s) == nil && s.SessionID == session {
			return s.Bridge
		}
	}

	return ""
}

// head is the start of a file, nothing when it can't be read.
func head(file string, size int64) []byte {
	f, err := os.Open(file) //nolint:gosec // it is the agent's
	if err != nil {
		return nil
	}

	defer func() { _ = f.Close() }()

	b, _ := io.ReadAll(io.LimitReader(f, size))

	return b
}
