package agent

import (
	"encoding/json"
	"net/netip"
	"net/url"
	"path/filepath"
	"regexp"
)

// openCodeID is the id of a session, as OpenCode's web app takes it.
var openCodeID = regexp.MustCompile(`^ses_[A-Za-z0-9_-]+$`)

// page is where the session can be opened: in the web app of the server that
// OpenCode runs in the background, if it does. Empty otherwise.
//
// The server notes its process and its address in service.json, whose format
// isn't documented. Its password is there too, which is a secret: it is neither
// read nor a part of the link, so the browser has to be signed in.
func (o *OpenCode) page(session string) string {
	if !openCodeID.MatchString(session) {
		return ""
	}

	var service struct {
		PID int    `json:"pid"`
		URL string `json:"url"`
	}

	note := head(filepath.Join(o.Env.OpenCodeState, "service.json"), sessionFileSize)
	if json.Unmarshal(note, &service) != nil || !alive(service.PID) {
		return ""
	}

	u, err := url.Parse(service.URL)
	if err != nil || u.Host == "" {
		return ""
	}

	// One that listens on every address of the machine is at none of that name.
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && ip.IsUnspecified() {
		u.Host = "127.0.0.1:" + u.Port()
	}

	page := url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/", RawQuery: url.Values{"session": {session}}.Encode()}

	return page.String()
}
