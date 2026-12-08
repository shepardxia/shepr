package chat

import (
	"encoding/json"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestAttachmentPrompt(t *testing.T) {
	msg := message{author: "rook", images: []attachment{{path: "/room/first chart.png"}, {path: "/room/second.png"}}}
	const paths = "/room/first chart.png\n/room/second.png"
	if got := msg.String(); got != "rook: "+paths {
		t.Fatalf("image-only message: %q", got)
	}
	msg.text = "Compare these"
	if got := msg.String(); got != "rook: Compare these\n"+paths {
		t.Fatalf("captioned message: %q", got)
	}
}

func TestPastePathsAsText(t *testing.T) {
	m := newModel(newRoom())
	for _, path := range []string{"/tmp/report.pdf", "/missing/plot 1.png", "file:///tmp/plot.png", "//server/plots/chart.png", "/unknown"} {
		m.handle(tea.PasteMsg{Content: path})
		if m.input.Value() != path || m.loading != nil || len(m.images) != 0 {
			t.Fatalf("paste changed %q", path)
		}
		m.handle(tea.KeyPressMsg{Code: tea.KeyEnter})
		msg := m.c.transcript[len(m.c.transcript)-1]
		if msg.text != path || len(msg.images) != 0 || msg.audience != roomAudience {
			t.Fatalf("unexpected post for %q: %+v", path, msg)
		}
	}
}

func TestImagePostSocket(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fen_[alternating].png")
	c := newRoom()
	m := newModel(c)
	exchange := func(p post) postReply {
		t.Helper()
		server, client := net.Pipe()
		done := make(chan struct{})
		defer close(done)
		defer client.Close()
		go readPost(server, func(msg tea.Msg) { m.handle(msg) }, done)
		if err := json.NewEncoder(client).Encode(p); err != nil {
			t.Fatal(err)
		}
		var reply postReply
		if err := json.NewDecoder(client).Decode(&reply); err != nil {
			t.Fatal(err)
		}
		return reply
	}
	if r := exchange(post{Pane: "w1:p2"}); !r.Member || !r.SupportsImages {
		t.Fatal(r)
	}
	p, err := parsePost([]string{"rook", "--image", path})
	if err != nil {
		t.Fatal(err)
	}
	p.Pane = "w1:p2"
	if r := exchange(p); r.Error != "" {
		t.Fatal(r.Error)
	}
	if len(c.transcript) != 1 || len(c.transcript[0].images) != 1 || len(c.agents["w1:p3"].pending) != 1 {
		t.Fatal("image-only post handled like a membership probe")
	}
	block := c.render(c.transcript[0], 500, paneMath{}, io.Discard)
	if got := ansi.Strip(strings.Join(block.lines, "\n")); !strings.HasSuffix(got, "\n"+path) {
		t.Fatalf("transcript lost the agent's original path: %q", got)
	}
	p.Images = append(p.Images, "relative.png")
	if r := exchange(p); r.Error == "" || len(c.transcript) != 1 {
		t.Fatal("invalid image batch was partially posted")
	}
	p, err = parsePost([]string{"rook", "--image", path, "--image", path, "--", "--image", "as text"})
	if err != nil || len(p.Images) != 2 || p.Text != "--image as text" {
		t.Fatal(p, err)
	}
}

func TestCanceledPasteCannotSendNextDraft(t *testing.T) {
	m := newModel(newRoom())
	m.pasteClipboard()
	first := m.loading
	m.submit()
	m.handle(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m.pasteClipboard()
	next := m.loading
	img := attachment{name: "clipboard.png", path: "/room/clipboard-1.png"}
	m.handle(pasteResult{request: first, image: img})
	if m.loading != next || len(m.images) != 0 || len(m.c.transcript) != 0 {
		t.Fatal("a canceled paste changed the next draft")
	}
	m.submit()
	m.handle(pasteResult{request: next, image: img})
	if m.loading != nil || len(m.images) != 0 || len(m.c.transcript) != 1 || m.c.transcript[0].String() != human+": "+img.path {
		t.Fatal("the pending clipboard screenshot did not send")
	}
}
