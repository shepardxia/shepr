// Package chat is the shared chat pane for the agents in a herdr tab.
package chat

import (
	"os"
	"os/user"
	"strings"
)

var human = func() string {
	if u, err := user.Current(); err == nil {
		if f := strings.Fields(u.Name); len(f) > 0 {
			return f[0]
		}
	}
	return os.Getenv("USER")
}()

// The JSON names are also the wire format used by shepr post.
type message struct {
	Pane   string   `json:"pane"`
	Author string   `json:"name,omitempty"`
	Text   string   `json:"text,omitempty"`
	Paths  []string `json:"images,omitempty"`
}

func (m message) String() string {
	parts := m.Paths
	if m.Text != "" {
		parts = append([]string{m.Text}, parts...)
	}
	return m.Author + ": " + strings.Join(parts, "\n")
}

// Keep the last twelve public prompts for newcomers. The UI owns the transcript.
type chat struct {
	tab, self, dir string
	agents         map[string]*agent
	recent         []string
	show           func(message)
}

func (c *chat) note(text string) { c.show(message{Text: plainText(text)}) }
