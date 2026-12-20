package agent

import (
	"context"
	"time"
)

// titlePoll is how often to look for the name of a session while waiting for it.
const titlePoll = 100 * time.Millisecond

// awaitTitle is what read finds once that isn't empty, for which it is called at
// least once, and until the time given.
func awaitTitle(ctx context.Context, until time.Time, read func() (string, error)) (string, error) {
	late := time.NewTimer(time.Until(until))
	defer late.Stop()

	for {
		title, err := read()
		if title != "" || err != nil {
			return title, err
		}

		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-late.C:
			return "", nil
		case <-time.After(titlePoll):
		}
	}
}
