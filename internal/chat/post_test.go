package chat

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/shepardxia/shepr/internal/herdr"
)

func TestPostContactsOnlyTheMembersRoom(t *testing.T) {
	// Darwin limits Unix socket paths to 103 bytes.
	dir, err := os.MkdirTemp("/tmp", "shepr-post-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	c := newChat("w1:t1", "w1:p1")
	c.dir = filepath.Join(dir, "chat-1")
	if err := os.Mkdir(c.dir, 0700); err != nil {
		t.Fatal(err)
	}
	events := make(chan tea.Msg, 1)
	stop, err := listenPosts(c.dir, func(event tea.Msg) { events <- event }, t.Context().Done())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	// The agent joins from another tab. A second, unrelated room never replies.
	agent := herdr.Agent{PaneID: "w1:p2", Name: "rook", TabID: "w1:t2", Status: "idle"}
	c.syncRoster([]herdr.Agent{agent})
	c.add(agent.Name)
	c.syncRoster([]herdr.Agent{agent})
	other := filepath.Join(dir, "chat-2")
	if err := os.Mkdir(other, 0700); err != nil {
		t.Fatal(err)
	}
	unrelated, err := net.ListenUnix("unix", &net.UnixAddr{Net: "unix", Name: filepath.Join(other, "chat.sock")})
	if err != nil {
		t.Fatal(err)
	}
	defer unrelated.Close()
	result := make(chan error, 1)
	go func() { result <- (post{Pane: agent.PaneID, Name: agent.Name, Text: "testing"}).send(dir) }()
	select {
	case err := <-result:
		t.Fatalf("post never reached the room: %v", err)
	case event := <-events:
		msg := event.(postMsg)
		msg.reply <- c.acceptPost(msg.message)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if last := c.transcript[len(c.transcript)-1]; last.text != "testing" || last.author != "rook" {
		t.Fatal("post missing from the invited room")
	}
	unrelated.SetDeadline(time.Now().Add(10 * time.Millisecond))
	if conn, err := unrelated.Accept(); err == nil {
		conn.Close()
		t.Fatal("post contacted an unrelated room")
	} else if !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatal(err)
	}
	c.kick(agent.Name)
	if _, err := os.Lstat(filepath.Join(c.dir, agent.PaneID+".sock")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("kicked agent still has a posting address")
	}
}
