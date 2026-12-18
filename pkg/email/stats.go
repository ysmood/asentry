package email

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ysmood/asentry/pkg/event"
)

// statsOf is how a session went so far, in a few words for each thing known.
func statsOf(s *event.Stats) []string {
	if s == nil {
		return nil
	}

	return known(
		strings.TrimSpace(s.Model+" "+s.Effort),
		named("context", contextOf(s)),
		named("turn", spent(s.Turn)),
		named("session", spent(s.Session)),
	)
}

// known is those of the words that say something.
func known(words ...string) []string {
	var out []string

	for _, w := range words {
		if w = strings.TrimSpace(w); w != "" {
			out = append(out, w)
		}
	}

	return out
}

// named is a value with what it is, empty when there is no value.
func named(name, value string) string {
	if value == "" {
		return ""
	}

	return name + " " + value
}

// contextOf is how full the model's context is.
func contextOf(s *event.Stats) string {
	if s.Context == 0 || s.Window == 0 {
		return tokens(s.Context)
	}

	return fmt.Sprintf("%d%%", percent(s.Context, s.Window))
}

// spent is the time and the money something took.
func spent(u event.Usage) string {
	return strings.Join(known(duration(u.Time), cost(u.Cost)), ", ")
}

// percent is part of whole, rounded down, so only all of it is 100.
func percent(part, whole int) int { return part * 100 / whole }

// tokens is n in the units people think of tokens in, empty for none.
func tokens(n int) string {
	const k, m = 1_000, 1_000_000

	switch {
	case n < k:
		return count(n)
	case n < 10*k:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/k), ".0") + "K"
	case n < m:
		return fmt.Sprintf("%dK", n/k)
	default:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/m), ".0") + "M"
	}
}

func count(n int) string {
	if n == 0 {
		return ""
	}

	return strconv.Itoa(n)
}

func cost(dollars float64) string {
	if dollars == 0 {
		return ""
	}

	if dollars < 0.01 {
		return "under $0.01"
	}

	return fmt.Sprintf("$%.2f", dollars)
}

func duration(d time.Duration) string {
	const day = 24 * time.Hour

	switch {
	case d <= 0:
		return ""
	case d < time.Second:
		return "under 1s"
	case d < time.Minute:
		return fmt.Sprintf("%ds", d/time.Second)
	case d < time.Hour:
		return fmt.Sprintf("%dm %ds", d/time.Minute, d%time.Minute/time.Second)
	case d < day:
		return fmt.Sprintf("%dh %dm", d/time.Hour, d%time.Hour/time.Minute)
	default:
		return fmt.Sprintf("%dd %dh", d/day, d%day/time.Hour)
	}
}
