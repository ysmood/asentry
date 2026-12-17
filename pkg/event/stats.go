package event

import "time"

// Stats is how a session went so far, as far as its agent tells.
type Stats struct {
	// Model and Effort are what the agent thinks with now, and how hard.
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	// Context is how many tokens the model was last given and gave, and Window how
	// many it can take.
	Context int `json:"context,omitempty"`
	Window  int `json:"window,omitempty"`
	// Turns is how many prompts there were.
	Turns int `json:"turns,omitempty"`
	// Turn is since the last prompt, and Session since the first.
	Turn    Usage `json:"turn"`
	Session Usage `json:"session"`
}

// Usage is what some work took.
type Usage struct {
	// Time is how long the agent worked, without the time between the turns.
	Time time.Duration `json:"time,omitempty"`
	// Calls is how many times the model was called.
	Calls int `json:"calls,omitempty"`
	// Input is the tokens the model had to read anew, CacheRead the ones it had
	// cached, and CacheWrite the ones it cached then. They don't overlap.
	Input      int `json:"input,omitempty"`
	CacheRead  int `json:"cache_read,omitempty"`
	CacheWrite int `json:"cache_write,omitempty"`
	// Output is the tokens the model wrote, its thinking included.
	Output int `json:"output,omitempty"`
	// Cost is in US dollars, 0 when the agent doesn't tell.
	Cost float64 `json:"cost,omitempty"`
}

// Plus is what u and v took together.
func (u Usage) Plus(v Usage) Usage {
	return Usage{
		Time: u.Time + v.Time, Calls: u.Calls + v.Calls,
		Input: u.Input + v.Input, CacheRead: u.CacheRead + v.CacheRead, CacheWrite: u.CacheWrite + v.CacheWrite,
		Output: u.Output + v.Output, Cost: u.Cost + v.Cost,
	}
}

// In is all the tokens the model was given.
func (u Usage) In() int { return u.Input + u.CacheRead + u.CacheWrite }
