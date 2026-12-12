// Package herdr is the part of herdr's socket API shepr uses.
package herdr

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Error is a refusal from herdr, such as agent_blocked.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// Call decodes one Herdr reply into result. Pass nil for commands with no output.
func Call(method string, params, result any) error {
	path := os.Getenv("HERDR_SOCKET_PATH")
	if path == "" {
		home, _ := os.UserHomeDir()
		path = filepath.Join(home, ".config", "herdr", "herdr.sock")
	}
	conn, err := net.DialTimeout("unix", path, 5*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	req := map[string]any{"id": "shepr", "method": method, "params": params}
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return err
	}
	reply := struct {
		Result any    `json:"result"`
		Error  *Error `json:"error"`
	}{Result: result}
	if err := json.NewDecoder(conn).Decode(&reply); err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	if reply.Error != nil {
		return reply.Error
	}
	return nil
}

// Code is the code of the herdr refusal in err, empty for any other error.
func Code(err error) string {
	var he *Error
	if errors.As(err, &he) {
		return he.Code
	}
	return ""
}

// Agent is the part of herdr's agent record shepr reads.
type Agent struct {
	Kind   string `json:"agent"`
	Name   string `json:"name"`
	Status string `json:"agent_status"`
	PaneID string `json:"pane_id"`
	TabID  string `json:"tab_id"`
}

// Handle uses a unique pane-based fallback until the agent chooses a name.
func (a Agent) Handle() string {
	if a.Name != "" {
		return a.Name
	}
	return a.Kind + "-" + strings.ReplaceAll(a.PaneID, ":", "-")
}

// Agents lists every live agent.
func Agents() ([]Agent, error) {
	var out struct {
		Agents []Agent `json:"agents"`
	}
	err := Call("agent.list", map[string]any{}, &out)
	return out.Agents, err
}

func GetAgent(name string) (Agent, error) {
	var out struct {
		Agent Agent `json:"agent"`
	}
	err := Call("agent.get", map[string]any{"target": name}, &out)
	return out.Agent, err
}

// Pane contains the fields shared by Herdr's layout and pane replies.
type Pane struct {
	PaneID string `json:"pane_id"`
	Label  string
	Cwd    string
	Rect   struct{ Width, Height int }
}

func (p Pane) Area() int { return p.Rect.Width * p.Rect.Height }

// Layout returns the sizes of panes in the same tab.
func Layout(pane string) ([]Pane, error) {
	var out struct {
		Layout struct{ Panes []Pane }
	}
	err := Call("pane.layout", map[string]any{"pane_id": pane}, &out)
	return out.Layout.Panes, err
}

// Split opens a shell beside target in its working directory.
func Split(target, direction string) (string, error) {
	var parent, child struct{ Pane Pane }
	if err := Call("pane.get", map[string]any{"pane_id": target}, &parent); err != nil {
		return "", err
	}
	params := map[string]any{
		"target_pane_id": target, "direction": direction, "cwd": parent.Pane.Cwd, "focus": false,
	}
	err := Call("pane.split", params, &child)
	return child.Pane.PaneID, err
}

// ClosePane closes pane and ends its process.
func ClosePane(pane string) error {
	return Call("pane.close", map[string]any{"pane_id": pane}, nil)
}

// Start launches an agent of kind under name in pane, a shell at its prompt.
func Start(name, kind, pane string) error {
	return Call("agent.start", map[string]any{"name": name, "kind": kind, "pane_id": pane}, nil)
}

// Prompt waits for herdr to submit text and Enter. Agent activity detection is
// not a delivery acknowledgment: a quiet agent may already have the prompt.
func Prompt(pane, text string) error {
	return Call("agent.prompt", map[string]any{"target": pane, "text": text}, nil)
}
