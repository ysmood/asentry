package agent

import (
	"encoding/json"
	"path/filepath"
	"strings"
)

// claudeTitleSize is more than what Claude Code notes about a name can be.
const claudeTitleSize = 64 << 10

// claudeTitle is what the user called the session with that transcript, which
// Claude Code notes in a file of the session's own, custom-title.json, when it is
// renamed. It adds the name to the transcript too, but not always. Empty when
// there is no such file, as in older versions, or it makes no sense: its format
// isn't documented.
func claudeTitle(transcript string) string {
	var t struct {
		CustomTitle string `json:"customTitle"` //nolint:tagliatelle // its name is Claude Code's
	}

	_ = json.Unmarshal(head(filepath.Join(claudeSessionDir(transcript), "custom-title.json"), claudeTitleSize), &t)

	return t.CustomTitle
}

// claudeSessionDir is where Claude Code keeps what else it has about the session
// with that transcript: beside <session>.jsonl, in a directory of the session's
// id. The transcript of a session started from the app can itself be deeper in
// that directory.
func claudeSessionDir(transcript string) string {
	beside := strings.TrimSuffix(transcript, filepath.Ext(transcript))
	id := filepath.Base(beside)

	for dir := filepath.Dir(transcript); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if filepath.Base(dir) == id {
			return dir
		}
	}

	return beside
}
