// Package chat is the shared chat pane for the agents in a herdr tab.
package chat

import (
	"os"
	"os/user"
	"strings"
	"time"
)

var human = func() string {
	if u, err := user.Current(); err == nil {
		if f := strings.Fields(u.Name); len(f) > 0 {
			return f[0]
		}
	}
	return os.Getenv("USER")
}()

type audience uint8

const (
	roomAudience audience = iota
	privateAudience
	noteAudience
)

// message is the source record for both display and newcomer recaps.
type message struct {
	author, pane, text string
	paths              []string
	at                 time.Time
	audience           audience
}

func (m message) String() string {
	parts := []string{}
	if m.text != "" {
		parts = append(parts, m.text)
	}
	parts = append(parts, m.paths...)
	return m.author + ": " + strings.Join(parts, "\n")
}

// The room keeps just the public messages it needs to welcome a newcomer.
type chat struct {
	tab, self, dir string
	agents         map[string]*agent
	recent         []message
	show           func(message)
}

func (c *chat) record(m message) {
	m.at = time.Now()
	if m.audience == roomAudience {
		c.recent = append(c.recent, m)
		if len(c.recent) > 12 {
			c.recent[0] = message{}
			c.recent = c.recent[1:]
		}
	}
	c.show(m)
}

func (c *chat) note(text string) { c.record(message{text: plainText(text), audience: noteAudience}) }
