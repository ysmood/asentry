package app

import (
	"context"
	"io"
	"path/filepath"

	"github.com/urfave/cli/v3"
	"github.com/ysmood/asentry/pkg/agent"
	"github.com/ysmood/asentry/pkg/skill"
)

func (a *App) skillCommand() *cli.Command {
	return &cli.Command{
		Name:     "skill",
		Category: categoryAgents,
		Usage:    "Print, or install, the skill that teaches an agent to use asentry",
		Description: "The skill is a SKILL.md: instructions for Claude Code, or any agent that reads one, on finding out\n" +
			"why an email didn't come, on routes, and on the settings. Your agents report without it.",
		Commands: []*cli.Command{
			{
				Name:  "install",
				Usage: "Write the skill where Claude Code looks for skills",
				Description: "That is " + skill.Name + " in the skills directory of each account of Claude Code.\n" +
					"Run it again after an upgrade of asentry. `asentry remove` takes the skill out of there too.",
				Flags: []cli.Flag{
					&cli.StringFlag{
						Name: dirFlag, TakesFile: true,
						Usage: "Write it into `DIR` instead, such as a project's .claude/skills",
					},
				},
				Action: a.skillInstall,
			},
		},
		Action: a.skill,
	}
}

func (a *App) skill(ctx context.Context, cmd *cli.Command) error {
	// It is a mistyped command.
	if cmd.Args().Present() {
		return showHelp(ctx, cmd)
	}

	_, err := io.WriteString(a.Stdout, skill.Text)

	return err
}

func (a *App) skillInstall(_ context.Context, cmd *cli.Command) error {
	if err := noArgs(cmd); err != nil {
		return err
	}

	dirs, err := skillDirs(cmd)
	if err != nil {
		return err
	}

	for _, d := range dirs {
		path, err := skill.Install(d)
		if err != nil {
			return err
		}

		a.infof("Installed the skill: %s", path)
	}

	a.infof("Sessions that start from now on have it.")

	return nil
}

// skillDirs is the directories of skills to install into: the one cmd names, or
// else those of Claude Code's accounts.
func skillDirs(cmd *cli.Command) ([]string, error) {
	if cmd.IsSet(dirFlag) {
		if cmd.String(dirFlag) == "" {
			return nil, usage(cmd, "--"+dirFlag+" is empty")
		}

		dir, err := filepath.Abs(cmd.String(dirFlag))

		return []string{dir}, err
	}

	p, c, err := load()
	if err != nil {
		return nil, err
	}

	env, err := agentEnv(p, c)
	if err != nil {
		return nil, err
	}

	dirs := (&agent.Claude{Env: env}).SkillDirs()
	if len(dirs) == 0 {
		return nil, &hintError{errNoClaude, "For another agent, name its directory of skills with --" + dirFlag}
	}

	return dirs, nil
}
