package chat

import (
	"encoding/json"
	"fmt"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/shepardxia/shepr/internal/herdr"
)

// Stand in for Herdr at its socket. The room and the posting client both use
// their normal transports, and the test sees the prompts each pane receives.
func herdrPrompts(t *testing.T) <-chan string {
	t.Helper()
	t.Setenv("TMPDIR", "/tmp") // Keep Unix socket addresses within Darwin's limit.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	socket := filepath.Join(home, "herdr.sock")
	t.Setenv("HERDR_SOCKET_PATH", socket)
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	prompts := make(chan string, 16)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			var req struct {
				Method string
				Params struct{ Target, Text string }
			}
			if json.NewDecoder(conn).Decode(&req) == nil {
				switch req.Method {
				case "agent.get":
					fmt.Fprintf(conn, "{\"result\":{\"agent\":{\"name\":%q,\"pane_id\":%q}}}\n", req.Params.Target, req.Params.Target)
				case "agent.prompt":
					prompts <- req.Params.Target + " ← " + req.Params.Text
					fmt.Fprintln(conn, `{"result":{}}`)
				}
			}
			conn.Close()
		}
	}()
	return prompts
}

func TestRoomConversation(t *testing.T) {
	prompts := herdrPrompts(t)
	dir, err := newRoomDir()
	if err != nil {
		t.Fatal(err)
	}
	c := newChat("tab", "room", dir)
	m := newModel(c)
	events := make(chan tea.Msg, 1)
	listener, err := listenPosts(dir, func(msg tea.Msg) { events <- msg }, t.Context().Done())
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	deliver := func() []string {
		for _, cmd := range c.dispatch() {
			m.handle(cmd())
		}
		var got []string
		for len(prompts) > 0 {
			got = append(got, <-prompts)
		}
		slices.Sort(got)
		return got
	}
	var roster []herdr.Agent
	for _, name := range []string{"fen", "rook", "wren"} {
		roster = append(roster, herdr.Agent{PaneID: name, Name: name, TabID: c.tab, Status: "idle"})
	}
	c.syncRoster(roster)
	if welcome := deliver(); len(welcome) != len(roster) || !strings.Contains(welcome[0], "shepr post "+filepath.Base(dir)+" <name>") {
		t.Fatalf("missing room address in welcome: %q", welcome)
	}
	const question = "@fen,@rook and @fen: check $x_i$ with `@wren` and @unknown"
	m.handle(tea.PasteMsg{Content: question})
	m.handle(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := deliver(); !slices.Equal(got, []string{"fen ← " + human + ": " + question, "rook ← " + human + ": " + question}) {
		t.Fatalf("directed prompts: %q", got)
	}
	result := make(chan error, 1)
	go func() { result <- Post([]string{filepath.Base(dir), "fen", "--image", "/tmp/plot.png", "Here it is."}) }()
	select {
	case err := <-result:
		t.Fatalf("post missed its room: %v", err)
	case event := <-events:
		m.handle(event)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	otherPrompts := deliver()
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if !strings.Contains(m.View().Content, "/tmp/plot.png") || len(otherPrompts) != 0 {
		t.Fatal("direct reply should appear in the room without prompting other agents")
	}
	const path = "/missing/my plot.png"
	roster[2].Status = "blocked"
	c.syncRoster(roster)
	m.handle(tea.PasteMsg{Content: path})
	m.handle(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := deliver(); !slices.Equal(got, []string{"fen ← " + human + ": " + path, "rook ← " + human + ": " + path}) {
		t.Fatalf("room prompts after a directed exchange: %q", got)
	}
	roster[2].Status = "idle"
	c.syncRoster(roster)
	if got := deliver(); !slices.Equal(got, []string{"wren ← " + human + ": " + path}) {
		t.Fatalf("delivery after wren became available: %q", got)
	}
}
