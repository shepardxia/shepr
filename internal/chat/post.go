package chat

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/shepardxia/shepr/internal/herdr"
)

const postTimeout = 5 * time.Second

type postReply struct {
	Error string `json:"error,omitempty"`
}

type postMsg struct {
	message message
	reply   chan postReply
}

func roomsDir() (string, error) {
	root, err := os.UserCacheDir()
	return filepath.Join(root, "shepr"), err
}

// Post sends the message to the room named in the agent's welcome.
func Post(args []string) error {
	usage := errors.New("usage: shepr post <room> <name> [--image <path>]... [--] [message] (use the room from your welcome)")
	if len(args) < 3 || !strings.HasPrefix(args[0], "chat-") || filepath.Base(args[0]) != args[0] {
		return usage
	}
	room, name := args[0], args[1]
	var p message
	args = args[2:]
	for len(args) > 0 && args[0] == "--image" {
		if len(args) < 2 || args[1] == "" {
			return usage
		}
		path, err := filepath.Abs(args[1])
		if err != nil {
			return err
		}
		p.Paths = append(p.Paths, path)
		args = args[2:]
	}
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	p.Text = strings.Join(args, " ")
	if strings.TrimSpace(p.Text) == "" && len(p.Paths) == 0 {
		return usage
	}
	agent, err := herdr.GetAgent(name)
	if err != nil {
		return err
	}
	p.Pane, p.Author = agent.PaneID, agent.Handle()
	root, err := roomsDir()
	if err != nil {
		return err
	}
	conn, err := net.DialTimeout("unix", filepath.Join(root, room, "chat.sock"), postTimeout)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(postTimeout))
	if err := json.NewEncoder(conn).Encode(p); err != nil {
		return err
	}
	var reply postReply
	if err := json.NewDecoder(conn).Decode(&reply); err != nil {
		return err
	}
	if reply.Error != "" {
		return errors.New(reply.Error)
	}
	return nil
}

func newRoomDir() (string, error) {
	root, err := roomsDir()
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	return os.MkdirTemp(root, "chat-")
}

func listenPosts(dir string, send func(postMsg), done <-chan struct{}) (net.Listener, error) {
	listener, err := net.Listen("unix", filepath.Join(dir, "chat.sock"))
	if err != nil {
		return nil, err
	}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go readPost(conn, send, done)
		}
	}()
	return listener, nil
}

func readPost(conn net.Conn, send func(postMsg), done <-chan struct{}) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(postTimeout))
	var p message
	var result postReply
	defer func() { _ = json.NewEncoder(conn).Encode(result) }()
	if err := json.NewDecoder(conn).Decode(&p); err != nil {
		result.Error = err.Error()
		return
	}
	reply := make(chan postReply, 1)
	send(postMsg{message: p, reply: reply})
	select {
	case result = <-reply:
	case <-done:
		result.Error = "chat closed before acknowledging the request"
	case <-time.After(postTimeout):
		result.Error = "chat did not acknowledge the request"
	}
}

func (c *chat) acceptPost(msg message) postReply {
	a := c.agents[msg.Pane]
	if a == nil || !a.member {
		return postReply{Error: "your agent is not in this room"}
	}
	for _, path := range msg.Paths {
		if !filepath.IsAbs(path) || strings.IndexFunc(path, unicode.IsControl) >= 0 {
			return postReply{Error: "expected an absolute file path without control characters"}
		}
	}
	msg.Text = plainText(msg.Text)
	if strings.TrimSpace(msg.Text) == "" && len(msg.Paths) == 0 {
		return postReply{Error: "message is empty"}
	}
	if msg.Author == "" {
		msg.Author = a.info.Handle()
	}
	c.publish(msg)
	return postReply{}
}
