package app

import (
	"os"
	"path/filepath"

	"github.com/ysmood/asentry/pkg/agent"
	"github.com/ysmood/asentry/pkg/config"
)

// agentEnv is what the agents need to know, for the asentry home p.
func agentEnv(p config.Paths, c config.Config) (agent.Env, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return agent.Env{}, err
	}

	exe, err := os.Executable()
	if err != nil {
		return agent.Env{}, err
	}

	return agent.Env{
		Paths:       p,
		UserHome:    home,
		Exe:         exe,
		ClaudeDir:   os.Getenv("CLAUDE_CONFIG_DIR"),
		ClaudeDirs:  c.ClaudeDirs,
		CodexHome:   os.Getenv("CODEX_HOME"),
		OpenCodeDir: openCodeDir(home),
		Selects:     c.Selects,
	}, nil
}

// openCodeDir is where OpenCode looks for its config, on every OS.
func openCodeDir(home string) string {
	if d := os.Getenv("OPENCODE_CONFIG_DIR"); d != "" {
		return d
	}

	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "opencode")
	}

	return filepath.Join(home, ".config", "opencode")
}
