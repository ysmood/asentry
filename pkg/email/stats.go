package email

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ysmood/asentry/pkg/event"
)

// stats is how a session went, to show.
type stats struct {
	Facts []fact
	Rows  []row
}

// row is something the last turn took, and the whole session.
type row struct{ Name, Turn, Session string }

// unknown stands for what an agent doesn't tell.
const unknown = "-"

// statsOf is s to show, nil when there is nothing to.
func statsOf(s *event.Stats) *stats {
	if s == nil {
		return nil
	}

	out := &stats{}

	for _, f := range []fact{
		{"Model", s.Model},
		{"Effort", s.Effort},
		{"Context", contextOf(s)},
		{"Turns", count(s.Turns)},
	} {
		if f.Value != "" {
			out.Facts = append(out.Facts, f)
		}
	}

	for _, r := range []row{
		{"Time", duration(s.Turn.Time), duration(s.Session.Time)},
		{"Model calls", count(s.Turn.Calls), count(s.Session.Calls)},
		{"Tokens in", tokensIn(s.Turn), tokensIn(s.Session)},
		{"Tokens out", tokens(s.Turn.Output), tokens(s.Session.Output)},
		{"Cost", cost(s.Turn.Cost), cost(s.Session.Cost)},
	} {
		if r.Turn == "" && r.Session == "" {
			continue
		}

		for _, v := range []*string{&r.Turn, &r.Session} {
			if *v == "" {
				*v = unknown
			}
		}

		out.Rows = append(out.Rows, r)
	}

	if len(out.Facts) == 0 && len(out.Rows) == 0 {
		return nil
	}

	return out
}

// contextOf is how full the model's context is.
func contextOf(s *event.Stats) string {
	if s.Context == 0 || s.Window == 0 {
		return tokens(s.Context)
	}

	return fmt.Sprintf("%s of %s (%d%%)", tokens(s.Context), tokens(s.Window), percent(s.Context, s.Window))
}

func tokensIn(u event.Usage) string {
	in := u.In()
	if in == 0 || u.CacheRead == 0 {
		return tokens(in)
	}

	return fmt.Sprintf("%s (%d%% cached)", tokens(in), percent(u.CacheRead, in))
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
