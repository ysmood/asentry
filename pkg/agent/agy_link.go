package agent

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"syscall"
)

// agyWeb is where a browser opens what an agy has that it can reach with Remote
// Control.
const agyWeb = "https://antigravity.google.com/r/"

var (
	// agyInstance is how agy's log names what Remote Control reaches it as.
	agyInstance = regexp.MustCompile(`\[remote-control-([A-Za-z0-9-]+)\]`)
	// agyID is an id of agy's, which becomes a part of an address.
	agyID = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
)

// agyLogHead is how much of a log to read for the instance, which it names when
// it starts.
const agyLogHead = 256 << 10

// agyPage is where the conversation with that transcript can be opened: in a
// browser, through the agy that runs in the background for Remote Control, if
// one does. Empty otherwise. The agy of the conversation itself can be reached
// too when it has Remote Control on, but tells no one as what.
//
// The address is documented, and where the instance is to be found isn't: the
// daemon notes its process and its log in daemon/cli-server.json, and the log
// names the instance.
func agyPage(transcript, conversation string) string {
	data := agyDataDir(transcript)
	if data == "" || !agyID.MatchString(conversation) {
		return ""
	}

	//nolint:tagliatelle // its names are agy's
	var daemon struct {
		PID     int    `json:"pid"`
		Mode    string `json:"mode"`
		LogFile string `json:"logFile"`
	}

	note := head(filepath.Join(data, "daemon", "cli-server.json"), sessionFileSize)
	if json.Unmarshal(note, &daemon) != nil || daemon.Mode != "remote-control" || !alive(daemon.PID) {
		return ""
	}

	m := agyInstance.FindSubmatch(head(daemon.LogFile, agyLogHead))
	if m == nil {
		return ""
	}

	return agyWeb + string(m[1]) + "?p=" + url.QueryEscape("c/"+conversation)
}

// agyDataDir is the directory of agy's data that a transcript is in, empty when
// that can't be told: the transcript is in the conversation's directory in brain.
func agyDataDir(transcript string) string {
	for dir := filepath.Dir(transcript); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if filepath.Base(dir) == "brain" {
			return filepath.Dir(dir)
		}
	}

	return ""
}

// alive reports whether the process with that id runs.
func alive(pid int) bool {
	if pid <= 0 {
		return false
	}

	// On Windows this fails for one that is gone, elsewhere never.
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}

	defer func() { _ = p.Release() }()

	if runtime.GOOS == "windows" {
		return true
	}

	// It asks for nothing but whether the process can be told to do something. It
	// is there too when it is someone else's.
	err = p.Signal(syscall.Signal(0))

	return err == nil || errors.Is(err, syscall.EPERM)
}
