//go:build windows

package app

import (
	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/launch"
)

// takeOver starts exe, which was replaced, as the server after this one: Windows
// can't run a program in the place of another.
func takeOver(p config.Paths, exe string) error { return launch.Server(exe, p) }
