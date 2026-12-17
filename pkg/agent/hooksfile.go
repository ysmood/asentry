package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/ysmood/asentry/pkg/fsx"
)

// hooksFile is a JSON file of hooks that others may have theirs in too: an
// object whose "hooks" maps each event to a list of groups. Everything that
// isn't asentry's stays as it is, in its order.
type hooksFile struct {
	path string
	// ours tells the groups that are asentry's.
	ours func(group json.RawMessage) bool
	// backup is where the file is copied to before it is changed.
	backup string
}

// member is one name and value of a JSON object. A map would lose their order.
type member struct {
	name  string
	value json.RawMessage
}

type object []member

// set makes asentry's groups in the file the ones in want, one per event at
// most, and reports whether that changed anything. A file left with nothing in
// it is removed.
func (f hooksFile) set(want map[string]json.RawMessage) (bool, error) {
	// Whoever links the file elsewhere wants it kept there.
	path, err := filepath.EvalSymlinks(f.path)
	if err != nil {
		path = f.path
	}

	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}

	if len(want) == 0 && len(f.places(old)) == 0 {
		return false, nil
	}

	content, err := f.merge(old, want)
	if err != nil {
		return false, fmt.Errorf("%s: %w", f.path, err)
	}

	if same(old, content) {
		return false, nil
	}

	if old != nil {
		if err := fsx.WriteFile(f.backup, old, 0o600); err != nil {
			return false, err
		}
	}

	if content == nil {
		return true, os.Remove(path)
	}

	perm := os.FileMode(0o600)
	if fi, err := os.Stat(path); err == nil {
		perm = fi.Mode().Perm()
	}

	return true, fsx.WriteFile(path, content, perm)
}

// has reports whether set would change nothing, and where asentry's groups are
// now (see places).
func (f hooksFile) has(want map[string]json.RawMessage) (upToDate bool, places map[string]int, err error) {
	old, err := os.ReadFile(f.path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, nil, err
	}

	content, err := f.merge(old, want)
	if err != nil {
		return false, nil, fmt.Errorf("%s: %w", f.path, err)
	}

	places = f.places(old)

	return same(old, content) || (len(want) == 0 && len(places) == 0), places, nil
}

// places is where asentry's groups are in content: for each event that has one,
// which in its list that is.
func (f hooksFile) places(content []byte) map[string]int {
	var file struct {
		Hooks map[string][]json.RawMessage `json:"hooks"`
	}

	if json.Unmarshal(content, &file) != nil {
		return nil
	}

	places := map[string]int{}

	for name, groups := range file.Hooks {
		if i := slices.IndexFunc(groups, f.ours); i >= 0 {
			places[name] = i
		}
	}

	return places
}

// merge is the content of the file with asentry's groups replaced by want, nil
// when nothing is left to put in it.
func (f hooksFile) merge(old []byte, want map[string]json.RawMessage) ([]byte, error) {
	var file, hooks object

	if len(bytes.TrimSpace(old)) > 0 {
		if err := json.Unmarshal(old, &file); err != nil {
			return nil, err
		}
	}

	if v := file.get("hooks"); v != nil {
		if err := json.Unmarshal(v, &hooks); err != nil {
			return nil, err
		}
	}

	names := make([]string, 0, len(want))
	for n := range want {
		names = append(names, n)
	}

	slices.Sort(names)

	for _, m := range hooks {
		if !slices.Contains(names, m.name) {
			names = append(names, m.name)
		}
	}

	for _, n := range names {
		groups, err := f.groups(hooks.get(n), want[n])
		if err != nil {
			return nil, fmt.Errorf("hooks of %s: %w", n, err)
		}

		hooks = hooks.with(n, groups)
	}

	if len(hooks) == 0 {
		file = file.with("hooks", nil)
	} else {
		b, err := encode(hooks, "")
		if err != nil {
			return nil, err
		}

		file = file.with("hooks", b)
	}

	if len(file) == 0 {
		return nil, nil
	}

	return encode(file, "  ")
}

// groups is the list of groups in old with asentry's replaced by want, or taken
// out when want is nil; nil when none is left. A replaced group keeps its place,
// and a new one goes last, as agents know the hooks the user approved by their
// place.
func (f hooksFile) groups(old, want json.RawMessage) (json.RawMessage, error) {
	var groups, out []json.RawMessage

	if old != nil {
		if err := json.Unmarshal(old, &groups); err != nil {
			return nil, err
		}
	}

	for _, g := range groups {
		if !f.ours(g) {
			out = append(out, g)
		} else if want != nil {
			out = append(out, want)
			want = nil
		}
	}

	if want != nil {
		out = append(out, want)
	}

	if len(out) == 0 {
		return nil, nil
	}

	return encode(out, "")
}

// encode is v as JSON, with <, > and &, common in commands, left as they are.
func encode(v any, indent string) ([]byte, error) {
	var b bytes.Buffer

	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", indent)

	err := e.Encode(v)

	return b.Bytes(), err
}

// same reports whether a and b say the same, however they are laid out.
func same(a, b []byte) bool {
	var ca, cb bytes.Buffer

	if json.Compact(&ca, a) != nil || json.Compact(&cb, b) != nil {
		return len(a) == 0 && len(b) == 0
	}

	return bytes.Equal(ca.Bytes(), cb.Bytes())
}

// get is the value of that name, nil when there is none.
func (o object) get(name string) json.RawMessage {
	for _, m := range o {
		if m.name == name {
			return m.value
		}
	}

	return nil
}

// with is o with the value of that name replaced, added last, or when value is
// nil, taken out.
func (o object) with(name string, value json.RawMessage) object {
	i := slices.IndexFunc(o, func(m member) bool { return m.name == name })

	switch {
	case i < 0 && value == nil:
		return o
	case i < 0:
		return append(o, member{name, value})
	case value == nil:
		return slices.Delete(o, i, i+1)
	}

	o[i].value = value

	return o
}

// UnmarshalJSON implements json.Unmarshaler.
func (o *object) UnmarshalJSON(b []byte) error {
	d := json.NewDecoder(bytes.NewReader(b))

	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return errors.Join(errors.New("not a JSON object"), err)
	}

	for d.More() {
		t, err := d.Token()
		if err != nil {
			return err
		}

		name, _ := t.(string)

		var v json.RawMessage
		if err := d.Decode(&v); err != nil {
			return err
		}

		*o = append(*o, member{name, v})
	}

	return nil
}

// MarshalJSON implements json.Marshaler.
func (o object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer

	b.WriteByte('{')

	for i, m := range o {
		if i > 0 {
			b.WriteByte(',')
		}

		name, err := encode(m.name, "")
		if err != nil {
			return nil, err
		}

		b.Write(name)
		b.WriteByte(':')
		b.Write(m.value)
	}

	b.WriteByte('}')

	return b.Bytes(), nil
}
