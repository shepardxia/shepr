package chat_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shepardxia/shepr/internal/chat"
)

func TestRoomConversation(t *testing.T) {
	t.Setenv("TMPDIR", "/tmp")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	t.Setenv("HERDR_TAB_ID", "test")
	t.Setenv("HERDR_PANE_ID", "room")
	sock := filepath.Join(home, "herdr.sock")
	t.Setenv("HERDR_SOCKET_PATH", sock)
	server, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	prompts := make(chan string, 16)
	go func() {
		for {
			c, err := server.Accept()
			if err != nil {
				return
			}
			var req struct {
				Method string
				Params struct{ Target, Text string }
			}
			if json.NewDecoder(c).Decode(&req) == nil {
				switch req.Method {
				case "agent.list":
					fmt.Fprintln(c, `{"result":{"agents":[{"name":"fen","pane_id":"fen","tab_id":"test","agent_status":"idle"},{"name":"rook","pane_id":"rook","tab_id":"test","agent_status":"idle"}]}}`)
				case "agent.get":
					fmt.Fprintf(c, "{\"result\":{\"agent\":{\"name\":%q,\"pane_id\":%q}}}\n", req.Params.Target, req.Params.Target)
				case "agent.prompt":
					prompts <- req.Params.Target + " ← " + req.Params.Text
					fmt.Fprintln(c, `{"result":{}}`)
				}
			}
			c.Close()
		}
	}()
	in, commands := io.Pipe()
	display, out := io.Pipe()
	events := make(chan string, 16)
	go func() {
		defer close(events)
		lines := bufio.NewScanner(display)
		for lines.Scan() {
			events <- lines.Text()
		}
	}()
	exited := make(chan error, 1)
	go func() { exited <- chat.Serve(in, out); out.Close() }()
	defer func() {
		commands.Close()
		if err := <-exited; err != nil {
			t.Error(err)
		}
	}()
	next := func(ch <-chan string) string {
		t.Helper()
		select {
		case s := <-ch:
			return s
		case <-time.After(4 * time.Second):
			t.Fatal("room did not respond")
			return ""
		}
	}
	var ready struct{ Directory string }
	if err := json.Unmarshal([]byte(next(events)), &ready); err != nil {
		t.Fatal(err)
	}
	room := filepath.Base(ready.Directory)
	for range 2 {
		if !strings.Contains(next(prompts), "shepr post "+room+" <name>") {
			t.Fatal("wrong welcome address")
		}
	}
	json.NewEncoder(commands).Encode(map[string]string{"action": "send", "text": "@fen hello, literal `@rook`"})
	if got := next(prompts); !strings.HasPrefix(got, "fen ←") {
		t.Fatal(got)
	}
	if err := chat.Post([]string{room, "fen", "--image", "/tmp/my plot.png", "Here."}); err != nil {
		t.Fatal(err)
	}
	for {
		if strings.Contains(next(events), "/tmp/my plot.png") {
			break
		}
	}
	fmt.Fprintln(commands, `{"action":"send","text":"@fen @rook next question"}`)
	got := next(prompts) + "\n" + next(prompts)
	if strings.Count(got, "next question") != 2 || !strings.Contains(got, "fen ←") || !strings.Contains(got, "rook ←") {
		t.Fatal(got)
	}
}
