package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/asentry/pkg/skill"
)

// Claude is Claude Code. It loads every plugin in its config directory's
// skills directory by itself, so asentry's hooks are such a plugin, and nothing
// is written to Claude's settings. Each account has a config directory of its
// own; all of them link to one copy of the plugin.
type Claude struct {
	Env Env
}

// claudeLink is where an account's config directory links to the plugin.
var claudeLink = filepath.Join("skills", pluginName)

// claudeManifest is where a plugin describes itself.
var claudeManifest = filepath.Join(".claude-plugin", "plugin.json")

// claudeHooks is where a plugin lists its hooks.
var claudeHooks = filepath.Join("hooks", "hooks.json")

// Name implements Agent.
func (c *Claude) Name() string { return "claude" }

// Present implements Agent.
func (c *Claude) Present() bool { return len(c.Accounts()) > 0 }

// Accounts lists the config directories Claude Code is used with: ~/.claude,
// each ~/.claude-* it has worked in, and the ones it was told of.
func (c *Claude) Accounts() []string {
	dirs := []string{filepath.Join(c.Env.UserHome, ".claude")}

	entries, _ := os.ReadDir(c.Env.UserHome)
	for _, e := range entries {
		d := filepath.Join(c.Env.UserHome, e.Name())
		if _, err := os.Stat(filepath.Join(d, "projects")); err == nil && strings.HasPrefix(e.Name(), ".claude-") {
			dirs = append(dirs, d)
		}
	}

	dirs = append(append(dirs, c.Env.ClaudeDir), c.Env.ClaudeDirs...)

	var accounts, seen []string

	for _, d := range dirs {
		if fi, err := os.Stat(d); err != nil || !fi.IsDir() {
			continue
		}

		// One directory can go by several names.
		id, err := filepath.EvalSymlinks(d)
		if err != nil || slices.Contains(seen, id) {
			continue
		}

		seen = append(seen, id)
		accounts = append(accounts, d)
	}

	return accounts
}

// SkillDirs is where Claude Code looks for skills, for each account.
func (c *Claude) SkillDirs() []string {
	accounts := c.Accounts()
	dirs := make([]string, len(accounts))

	for i, a := range accounts {
		dirs[i] = filepath.Join(a, "skills")
	}

	return dirs
}

// Install implements Agent.
func (c *Claude) Install() ([]string, error) {
	if err := writeFiles(c.Env.Paths.ClaudePlugin(), c.plugin()); err != nil {
		return nil, err
	}

	var made []string

	for _, a := range c.Accounts() {
		at := filepath.Join(a, claudeLink)
		if err := c.link(at); err != nil {
			return made, err
		}

		made = append(made, at)
	}

	return made, nil
}

// Remove implements Agent. It also takes out the skill, which Install leaves to
// the user to put in.
func (c *Claude) Remove() ([]string, error) {
	var gone []string

	for _, a := range c.Accounts() {
		at := filepath.Join(a, claudeLink)
		if _, err := os.Lstat(at); err != nil || !c.ours(at) {
			continue
		}

		// Of a link, this removes the link.
		if err := os.RemoveAll(at); err != nil {
			return gone, err
		}

		gone = append(gone, at)
	}

	for _, d := range c.SkillDirs() {
		path, err := skill.Remove(d)
		if err != nil {
			return gone, err
		}

		if path != "" {
			gone = append(gone, path)
		}
	}

	return gone, os.RemoveAll(c.Env.Paths.ClaudePlugin())
}

// Places implements Agent.
func (c *Claude) Places() ([]Place, error) {
	var places []Place

	for _, a := range c.Accounts() {
		p := Place{Path: filepath.Join(a, claudeLink), State: Missing}

		if _, err := os.Lstat(p.Path); err == nil && c.ours(p.Path) {
			if p.State, err = filesState(p.Path, c.plugin()); err != nil {
				return nil, err
			}
		}

		places = append(places, p)
	}

	return places, nil
}

// Notes implements Agent.
func (c *Claude) Notes() Notes { return Notes{} }

// link has the directory at lead to the plugin: as a link, or where those can't
// be made, as on Windows without developer mode, as a copy.
func (c *Claude) link(at string) error {
	if _, err := os.Lstat(at); err == nil {
		if !c.ours(at) {
			return fmt.Errorf("%s is there already and isn't asentry's: move it away first", at)
		}

		if err := os.RemoveAll(at); err != nil {
			return err
		}
	}

	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		return err
	}

	dir := c.Env.Paths.ClaudePlugin()
	if err := os.Symlink(dir, at); err == nil {
		return nil
	}

	return os.CopyFS(at, os.DirFS(dir))
}

// ours reports whether what is at a link's place was put there by asentry: a
// link to the plugin, or to one that is gone, or a copy of it.
func (c *Claude) ours(at string) bool {
	if to, err := os.Readlink(at); err == nil {
		if _, err := os.Stat(at); err != nil || to == c.Env.Paths.ClaudePlugin() {
			return true
		}
	}

	var m manifest

	b, err := os.ReadFile(filepath.Join(at, claudeManifest))

	return err == nil && json.Unmarshal(b, &m) == nil && m.Name == pluginName
}

// manifest is how a plugin describes itself.
type manifest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// claudeMatcher is the hooks to run when an event is about something that
// matches: what that is, a tool's name or a notification's type, depends on the
// event.
type claudeMatcher struct {
	Matcher string        `json:"matcher,omitempty"`
	Hooks   []claudeEntry `json:"hooks"`
}

// claudeEntry is a command Claude Code runs. With args given, no shell comes in
// between, so nothing in them needs quoting.
type claudeEntry struct {
	Type    string   `json:"type"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
	Timeout int      `json:"timeout"`
}

// plugin is the files of the plugin. It has hooks for every event asentry can
// report, whichever the user selected, so selecting others changes nothing here.
func (c *Claude) plugin() map[string]any {
	on := func(matcher string) []claudeMatcher {
		return []claudeMatcher{{Matcher: matcher, Hooks: []claudeEntry{{
			Type: commandHook, Command: c.Env.Exe, Args: c.Env.hookArgs(c.Name()), Timeout: hookTimeout,
		}}}}
	}

	return map[string]any{
		claudeManifest: manifest{Name: pluginName, Description: "Reports what Claude Code does by email."},
		claudeHooks: map[string]any{"hooks": map[string]any{
			onStop:         on(""),
			"StopFailure":  on(""),
			"Notification": on("permission_prompt|idle_prompt"),
			onPreToolUse:   on("AskUserQuestion|ExitPlanMode"),
			onSessionStart: on(""),
			onSessionEnd:   on(""),
		}},
	}
}

// claudePayload is what Claude Code passes its hooks, as far as asentry uses it.
type claudePayload struct {
	HookEventName        string          `json:"hook_event_name"`
	SessionID            string          `json:"session_id"`
	TranscriptPath       string          `json:"transcript_path"`
	Cwd                  string          `json:"cwd"`
	AgentID              string          `json:"agent_id"`
	LastAssistantMessage string          `json:"last_assistant_message"`
	Error                string          `json:"error"`
	ErrorDetails         string          `json:"error_details"`
	NotificationType     string          `json:"notification_type"`
	Message              string          `json:"message"`
	ToolName             string          `json:"tool_name"`
	ToolInput            json.RawMessage `json:"tool_input"`
	Source               string          `json:"source"`
	Model                string          `json:"model"`
	Effort               struct {
		Level string `json:"level"`
	} `json:"effort"`
	ContextWindow struct {
		Size int `json:"context_window_size"`
	} `json:"context_window"`
}

// Parse implements Agent.
func (c *Claude) Parse(payload []byte) (event.Event, bool, error) {
	var p claudePayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return event.Event{}, false, err
	}

	e := event.Event{
		Agent:   c.Name(),
		Session: p.SessionID,
		Dir:     p.Cwd,
		Account: c.account(p.TranscriptPath),
		Link:    c.page(p.SessionID, p.TranscriptPath),
		Stats:   &event.Stats{Model: p.Model, Effort: p.Effort.Level, Window: p.ContextWindow.Size},

		Transcript: p.TranscriptPath,
	}

	switch p.HookEventName {
	case onStop:
		e.Kind, e.Text = event.Done, p.LastAssistantMessage
	case "StopFailure":
		e.Kind, e.Text = event.Failed, p.LastAssistantMessage
		e.Error, e.Detail, e.Subagent = p.Error, p.ErrorDetails, p.AgentID
	case "Notification":
		switch p.NotificationType {
		case "permission_prompt":
			e.Kind, e.Text = event.Permission, p.Message
		case "idle_prompt":
			e.Kind, e.Text = event.Idle, p.Message
		}
	case onPreToolUse:
		e.Kind, e.Text = claudeQuestion(p.ToolName, p.ToolInput)
	case onSessionStart:
		// It also fires when a session goes on after its context was compacted.
		if p.Source != "compact" {
			e.Kind = event.Start
		}
	case onSessionEnd:
		e.Kind = event.End
	}

	return e, e.Kind != "", nil
}

// account names the account of the session with that transcript, which is in
// the account's config directory. Empty when there is only one.
func (c *Claude) account(transcript string) string {
	dir := claudeConfigDir(transcript)
	if dir == "" || len(c.Accounts()) < 2 {
		return ""
	}

	return strings.TrimPrefix(filepath.Base(dir), ".")
}

// claudeConfigDir is the config directory a transcript is in, empty when that
// can't be told. A transcript is in its projects, at <project>/<session>.jsonl,
// and that of a session started from the app also deeper, in a directory of the
// session's.
func claudeConfigDir(transcript string) string {
	for dir := filepath.Dir(transcript); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if filepath.Base(dir) == "projects" {
			return filepath.Dir(dir)
		}
	}

	return ""
}

// claudeQuestion is what a tool that waits for the user asks them.
func claudeQuestion(tool string, input json.RawMessage) (event.Kind, string) {
	switch tool {
	case "AskUserQuestion":
		return event.Question, questions(input)
	case "ExitPlanMode":
		var in struct {
			Plan string `json:"plan"`
		}

		_ = json.Unmarshal(input, &in)

		return event.Question, strings.TrimSpace("**Approve this plan?**\n\n" + in.Plan)
	}

	return "", ""
}
