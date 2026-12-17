// Package settle finds out whether a turn failed, for an agent that only tells
// of failed attempts, which it may recover from (see agent.Retrier). The first
// failed attempt of a turn is recorded in a file, and a process in the
// background waits for the turn to end. An attempt that succeeds removes the
// file, which ends the wait.
package settle

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/ysmood/asentry/pkg/agent"
	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/event"
)

const (
	// poll is how often to look whether the turn ended.
	poll = 250 * time.Millisecond
	// maxAge is when a turn's file is of no use anymore.
	maxAge = 24 * time.Hour
)

// GiveUp is how long to wait for a turn to end: longer than agents keep trying.
const GiveUp = 30 * time.Minute

// Turn is a turn with a failed attempt, and the event to report if it failed.
type Turn struct {
	Attempt agent.Attempt `json:"attempt"`
	Event   event.Event   `json:"event"`
	// ID tells the waits for one turn apart, when it recovered in between.
	ID string `json:"id"`
}

// Begin records that an attempt failed. started is false when the turn is being
// waited for already; else the caller has to have file waited for (see Wait).
func Begin(p config.Paths, a agent.Attempt, e event.Event) (file string, started bool, err error) {
	if err := os.MkdirAll(p.Turns(), 0o700); err != nil {
		return "", false, err
	}

	forget(p)

	b, err := json.Marshal(Turn{Attempt: a, Event: e, ID: rand.Text()})
	if err != nil {
		return "", false, err
	}

	file = name(p, e.Agent, a)

	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return file, false, nil
	}

	if err != nil {
		return "", false, err
	}

	_, err = f.Write(b)

	return file, true, errors.Join(err, f.Close())
}

// Recovered records that an attempt of a's turn succeeded.
func Recovered(p config.Paths, agentName string, a agent.Attempt) {
	// Nearly always there is nothing to remove.
	_ = os.Remove(name(p, agentName, a))
}

// Wait waits for the turn recorded in file to end, asking ended, and returns the
// event to report. failed is false when there is nothing to: the turn recovered,
// or the user stopped it. The file is left, so an attempt reported late doesn't
// start another wait.
func Wait(
	ctx context.Context, file string, ended func(agent.Attempt, *event.Event) (ended, failed bool, err error),
) (e event.Event, failed bool, err error) {
	record, err := os.ReadFile(file)
	if err != nil {
		return e, false, ignoreMissing(err)
	}

	var t Turn
	if err := json.Unmarshal(record, &t); err != nil {
		return e, false, err
	}

	for {
		// Look at the file first: once it is gone, or another wait's, how the turn
		// ends isn't this one's to tell.
		now, err := os.ReadFile(file)
		if err != nil || !bytes.Equal(now, record) {
			return t.Event, false, ignoreMissing(err)
		}

		over, failed, err := ended(t.Attempt, &t.Event)
		if err != nil || over {
			return t.Event, failed, err
		}

		select {
		case <-ctx.Done():
			return t.Event, false, ctx.Err()
		case <-time.After(poll):
		}
	}
}

func ignoreMissing(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	return err
}

// name is the file of a's turn. Its id comes from outside, so it isn't the
// file's name itself.
func name(p config.Paths, agentName string, a agent.Attempt) string {
	sum := sha256.Sum256([]byte(agentName + "/" + a.Turn))

	return filepath.Join(p.Turns(), hex.EncodeToString(sum[:8])+".json")
}

// forget removes the files of turns long over.
func forget(p config.Paths) {
	entries, _ := os.ReadDir(p.Turns())
	for _, e := range entries {
		if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > maxAge {
			_ = os.Remove(filepath.Join(p.Turns(), e.Name()))
		}
	}
}
