package chat

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/shepardxia/shepr/internal/herdr"
)

type input struct {
	Action, Text string
	Paths        []string
}
type member struct {
	Name, Pane, Status, Waiting string
	Queued                      int
}
type roster struct {
	Members []member
	Addable []string
}

func (c *chat) roster() roster {
	var r roster
	choices := map[string]bool{}
	for _, a := range c.agents {
		name := a.info.Handle()
		if a.member {
			r.Members = append(r.Members, member{name, a.info.PaneID, a.info.Status, a.waiting, len(a.pending)})
		} else {
			choices[name] = true
		}
		choices[a.info.Kind] = true
	}
	for name := range choices {
		r.Addable = append(r.Addable, name)
	}
	slices.Sort(r.Addable)
	slices.SortFunc(r.Members, func(a, b member) int { return strings.Compare(a.Pane, b.Pane) })
	return r
}

func Run() error {
	tab, self := os.Getenv("HERDR_TAB_ID"), os.Getenv("HERDR_PANE_ID")
	if tab == "" || self == "" {
		return errors.New("shepr chat runs as a herdr plugin pane")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return err
	}
	bun, err := exec.LookPath("bun")
	if err != nil {
		return err
	}
	return syscall.Exec(bun, []string{bun, filepath.Join(filepath.Dir(exe), "ui", "chat.ts"), exe}, os.Environ())
}

// Serve owns room state. Its parent owns the terminal. Closing stdin ends the room.
func Serve(commands io.Reader, display io.Writer) error {
	tab, self := os.Getenv("HERDR_TAB_ID"), os.Getenv("HERDR_PANE_ID")
	if tab == "" || self == "" {
		return errors.New("missing Herdr room context")
	}
	dir, err := newRoomDir()
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	done := make(chan struct{})
	defer close(done)
	events := make(chan any)
	send := func(e any) {
		select {
		case events <- e:
		case <-done:
		}
	}
	listener, err := listenPosts(dir, func(p postMsg) { send(p) }, done)
	if err != nil {
		return err
	}
	defer listener.Close()
	out := json.NewEncoder(display)
	var writeErr error
	emit := func(v any) {
		if writeErr == nil {
			writeErr = out.Encode(v)
		}
	}
	emit(map[string]any{"type": "ready", "directory": dir})
	c := chat{tab: tab, self: self, dir: dir, agents: map[string]*agent{}, show: func(m message) {
		emit(map[string]any{"type": "message", "author": m.author, "pane": m.pane, "text": m.text, "paths": m.paths, "time": m.at.Format("15:04")})
	}}
	go func() {
		dec := json.NewDecoder(commands)
		for {
			var in input
			if err := dec.Decode(&in); err != nil {
				send(err)
				return
			}
			send(in)
		}
	}()
	go func() {
		for {
			agents, err := herdr.Agents()
			send(rosterMsg{agents, err})
			select {
			case <-done:
				return
			case <-time.After(pollGap):
			}
		}
	}()
	var previous roster
	var starting bool
	for writeErr == nil {
		switch v := (<-events).(type) {
		case error:
			if errors.Is(v, io.EOF) {
				return nil
			}
			return v
		case postMsg:
			v.reply <- c.acceptPost(v.message)
		case deliveredMsg:
			c.delivered(v)
		case rosterMsg:
			if v.err == nil {
				c.syncRoster(v.agents)
			}

		case string:
			starting = false
			c.note(v)
		case input:
			switch v.Action {
			case "send":
				c.publish(message{author: human, text: plainText(v.Text), paths: v.Paths})
			case "kick":
				c.kick(v.Text)
			case "add":
				if starting {
					c.note("an agent is already starting")
				} else if start := c.add(v.Text); start != nil {
					starting = true
					go func() { send(start()) }()
				}
			}
		}
		c.dispatch(func(msg deliveredMsg) { send(msg) })
		r := c.roster()
		if !slices.Equal(r.Members, previous.Members) || !slices.Equal(r.Addable, previous.Addable) {
			emit(map[string]any{"type": "roster", "members": r.Members, "addable": r.Addable})
			previous = r
		}
	}
	return writeErr
}
