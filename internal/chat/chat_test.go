package chat

import (
	"fmt"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/shepardxia/shepr/internal/herdr"
)

func newRoom() *chat {
	c := newChat("w1:t1", "w1:p9")
	c.prompt = func(string, string) error { return nil }
	for i, name := range []string{"rook", "pauley"} {
		info := herdr.Agent{Name: name, PaneID: fmt.Sprintf("w1:p%d", i+2), TabID: c.tab, Status: "idle"}
		c.agents[info.PaneID] = &agent{info: info, member: true}
	}
	return c
}

func TestPrivateExchange(t *testing.T) {
	c := newRoom()
	for _, msg := range []message{
		{author: human, text: "@missing please review this"},
		{pane: "w1:p2", text: "@rook @missing mixed recipients"},
	} {
		if err := c.receive(msg); err == nil {
			t.Fatal("accepted a message with an unknown recipient")
		}
	}
	if len(c.transcript) != 0 || len(c.dispatch()) != 0 {
		t.Fatal("rejected message was recorded or partially delivered")
	}
	var targets []string
	c.prompt = func(pane, _ string) error { targets = append(targets, pane); return nil }
	for _, msg := range []message{
		{author: human, text: "@rook question"},
		{pane: "w1:p3", text: "room message"},
		{pane: "w1:p2", text: "answer"},
		{pane: "w1:p2", text: "private follow-up about `@pauley`"},
	} {
		if err := c.receive(msg); err != nil {
			t.Fatal(err)
		}
		for _, cmd := range c.dispatch() {
			c.delivered(cmd().(deliveredMsg))
		}
	}
	if !slices.Equal(targets, []string{"w1:p2", "w1:p2"}) {
		t.Fatalf("private exchange leaked: deliveries %v", targets)
	}
	if recap := c.recap(); len(recap) != 1 || recap[0].text != "room message" {
		t.Fatalf("private exchange leaked into newcomer recap: %v", recap)
	}
	for _, msg := range []message{{author: human, text: "back to the room"}, {pane: "w1:p2", text: "room reply"}} {
		if err := c.receive(msg); err != nil {
			t.Fatal(err)
		}
		for _, cmd := range c.dispatch() {
			c.delivered(cmd().(deliveredMsg))
		}
	}
	if len(targets) != 5 || targets[4] != "w1:p3" || len(c.recap()) != 3 {
		t.Fatal("addressing the room did not restore shared replies")
	}
	if err := c.receive(message{pane: "w1:p2", text: "@" + human + " this is for you"}); err != nil {
		t.Fatal(err)
	}
	if len(c.dispatch()) != 0 {
		t.Fatal("reply addressed to the human prompted the agents")
	}
}

func TestMultipleMentions(t *testing.T) {
	c := newRoom()
	c.agents["third"] = &agent{info: herdr.Agent{Name: "wren", PaneID: "third"}, member: true}
	text := "(@Rook,@pauley), @rook. Email x@example.com or use `@literal`."
	if err := c.receive(message{author: human, text: text}); err != nil {
		t.Fatal(err)
	}
	if len(c.recap()) != 0 {
		t.Fatal("direct message in room recap")
	}
	for pane, a := range c.agents {
		if pane == "third" {
			if len(a.pending) > 0 {
				t.Fatal("unmentioned member got message")
			}
		} else if !slices.Equal(a.pending, []string{human + ": " + text}) {
			t.Fatalf("wrong delivery: %v", a.pending)
		}
		a.pending = nil
	}
	if err := c.receive(message{pane: "w1:p2", text: "@wren, @pauley and @rook"}); err != nil {
		t.Fatal(err)
	}
	if len(c.agents["third"].pending) != 1 || len(c.agents["w1:p3"].pending) != 1 || len(c.agents["w1:p2"].pending) != 0 {
		t.Fatal("explicit reply did not reach the other named panes")
	}
	if err := c.receive(message{author: human, text: "@rook,@typo"}); err == nil || len(c.transcript) != 2 {
		t.Fatal("partial send for unknown target")
	}
}

func TestDeliveryOrderAndRetry(t *testing.T) {
	_, dialErr := net.Dial("unix", filepath.Join(t.TempDir(), "missing.sock"))
	for _, tc := range []struct {
		name  string
		err   error
		retry bool
	}{
		{"blocked", &herdr.Error{Code: "agent_blocked"}, true},
		{"disconnected", dialErr, true},
		{"timeout", &herdr.Error{Code: "timeout"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newRoom()
			a := c.agents["w1:p2"]
			var sent []string
			c.prompt = func(_, text string) error {
				sent = append(sent, text)
				if len(sent) == 1 {
					return tc.err
				}
				return nil
			}
			a.pending = []string{"one"}
			first := c.dispatch()[0]
			a.pending = []string{"two"}
			if len(c.dispatch()) != 0 {
				t.Fatal("overlapping submissions")
			}
			c.delivered(first().(deliveredMsg))
			if tc.retry && len(c.dispatch()) != 0 {
				t.Fatal("retry before roster poll")
			}
			c.syncRoster(c.members())
			for _, cmd := range c.dispatch() {
				c.delivered(cmd().(deliveredMsg))
			}
			want := "two"
			if tc.retry {
				want = "one\n\ntwo"
			}
			if !slices.Equal(sent, []string{"one", want}) {
				t.Fatalf("sent %q", sent)
			}
		})
	}
}

func TestKickDuringDelivery(t *testing.T) {
	c := newRoom()
	c.prompt = func(_, _ string) error { return &herdr.Error{Code: "agent_blocked"} }
	a := c.agents["w1:p2"]
	a.pending = []string{"old message"}
	first := c.dispatch()[0]
	c.kick("rook")
	leave := slices.Clone(a.pending)
	if len(c.dispatch()) != 0 {
		t.Fatal("overlapping submissions after kick")
	}
	c.delivered(first().(deliveredMsg))
	if !slices.Equal(a.pending, leave) {
		t.Fatal("late refusal resurrected the old batch")
	}
}

func TestInputAndMessageLayout(t *testing.T) {
	m := newModel(newChat("w1:t1", "w1:p9"))
	text := "I’m adding the shared infobar contract now; I’ll expose its native view and a layout call."
	m.Update(tea.PasteMsg{Content: text})
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	for _, width := range []int{40, 24, 60} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 12})
		words := strings.Fields(ansi.Strip(m.history.page))
		if len(words) < 2 || strings.Join(words[2:], " ") != text {
			t.Fatalf("clipped at width %d: %v", width, words)
		}
	}
	for _, event := range []tea.Msg{
		tea.PasteMsg{Content: "one\ntwo\nthree"},
		tea.KeyPressMsg{Code: tea.KeyEnter},
		tea.WindowSizeMsg{Width: 30, Height: 8},
	} {
		m.Update(event)
		lines := strings.Split(ansi.Strip(m.View().Content), "\n")
		if len(lines) > m.height {
			t.Fatal("input exceeds pane height")
		}
		if !m.View().AltScreen {
			t.Fatal("chat must own its screen")
		}
		for _, line := range lines {
			if ansi.StringWidth(line) > m.width {
				t.Fatalf("line overflows: %q", line)
			}
		}
		if m.View().MouseMode == tea.MouseModeNone {
			t.Fatal("mouse wheel must reach history")
		}
	}
	draft := "@missing keep this draft"
	m.input.SetValue(draft)
	m.submit()
	if m.input.Value() != draft {
		t.Fatal("rejected message erased the draft")
	}
}

func TestCompleteAndSubmit(t *testing.T) {
	m := newModel(newRoom())
	for _, tc := range []struct{ typed, want string }{
		{"@ro", "@rook "},
		{"@rook,@pa", "@rook,@pauley "},
		{"/ki", "/kick "},
		{"/kick ro", "/kick rook "},
		{"/he", "/help "},
	} {
		m.input.SetValue(tc.typed)
		m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		if m.input.Value() != tc.want {
			t.Fatalf("Tab on %q gave %q", tc.typed, m.input.Value())
		}
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.input.Value() != "" || len(m.c.transcript) != 1 || !strings.Contains(m.c.transcript[0].text, addUsage) {
		t.Fatal("completed /help did not open room help")
	}
	m.input.SetValue("/kick")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.input.Value() != "/kick" || !strings.Contains(m.c.transcript[1].text, kickUsage) {
		t.Fatal("incomplete command lost its draft or usage")
	}
}
