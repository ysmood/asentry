package agent

import (
	"encoding/json"
	"strings"
)

// question is something an agent asks the user. The agents' tools for it take
// much the same input.
type question struct {
	Question string   `json:"question"`
	Options  []option `json:"options"`
}

// option is an answer to choose: an object, or for some agents only its label.
type option struct {
	Label       string `json:"label"`
	Description string `json:"description"`
}

// UnmarshalJSON implements json.Unmarshaler.
func (o *option) UnmarshalJSON(b []byte) error {
	if json.Unmarshal(b, &o.Label) == nil {
		return nil
	}

	type plain option

	return json.Unmarshal(b, (*plain)(o))
}

// questions renders what a tool's input asks, as Markdown. The user is waited
// for whatever the input looks like, so one it can't read gives no text.
func questions(input json.RawMessage) string {
	var in struct {
		Questions []question `json:"questions"`
	}

	if json.Unmarshal(input, &in) != nil {
		return ""
	}

	return render(in.Questions)
}

// render is the questions as Markdown.
func render(asked []question) string {
	var b strings.Builder

	for _, q := range asked {
		b.WriteString("**" + q.Question + "**\n")

		for _, o := range q.Options {
			b.WriteString("- " + o.Label)

			if o.Description != "" {
				b.WriteString(": " + o.Description)
			}

			b.WriteByte('\n')
		}

		b.WriteByte('\n')
	}

	return strings.TrimSpace(b.String())
}
