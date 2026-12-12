package open

import (
	"fmt"

	"github.com/shepardxia/shepr/internal/herdr"
)

// chatShare is the part of the tab's height the chat strip takes.
const chatShare = 0.3

// node is one node of herdr's layout tree: a pane, or a split whose ratio is
// its first child's share.
type node struct {
	Type string `json:"type"`
	herdr.Pane
	Direction string  `json:"direction"`
	Ratio     float64 `json:"ratio"`
	First     *node   `json:"first"`
	Second    *node   `json:"second"`
}

// lead is the subtree's first pane in reading order.
func (n *node) lead() string {
	for n.Type != "pane" {
		n = n.First
	}
	return n.PaneID
}

func (n *node) panes() []herdr.Pane {
	if n.Type == "pane" {
		return []herdr.Pane{n.Pane}
	}
	return append(n.First.panes(), n.Second.panes()...)
}

// moveTo moves a live pane and returns the tab it created, if any.
func moveTo(pane string, dest map[string]any) (string, error) {
	var out struct {
		Result struct {
			Changed bool   `json:"changed"`
			Reason  string `json:"reason"`
			Created struct {
				TabID string `json:"tab_id"`
			} `json:"created_tab"`
		} `json:"move_result"`
	}
	if err := herdr.Call("pane.move", map[string]any{"pane_id": pane, "destination": dest, "focus": false}, &out); err != nil {
		return "", err
	}
	if !out.Result.Changed {
		return "", fmt.Errorf("move %s: %s", pane, out.Result.Reason)
	}
	return out.Result.Created.TabID, nil
}

// Herdr splits leaves, so chat starts below the first pane. Temporarily
// moving its siblings out promotes that split to the root. Recreate their
// original splits above chat, keeping every process in its original pane.
func (l layout) dock(panes []herdr.Pane) error {
	anchor := panes[0].PaneID
	away := map[string]bool{}
	hold := ""
	for _, pane := range panes[1:] {
		dest := map[string]any{"type": "tab", "tab_id": hold, "split": "right"}
		if hold == "" {
			dest = map[string]any{"type": "new_tab", "workspace_id": l.Workspace, "label": "shepr"}
		}
		created, err := moveTo(pane.PaneID, dest)
		if err != nil {
			return restore(l.Tab, anchor, away, err)
		}
		if hold == "" {
			hold = created
		}
		away[pane.PaneID] = true
	}
	back := func(p, target, direction string, ratio float64) error {
		_, err := moveTo(p, map[string]any{"type": "tab", "tab_id": l.Tab, "target_pane_id": target, "split": direction, "ratio": ratio})
		if err == nil {
			delete(away, p)
		}
		return err
	}
	if err := rebuild(l.Root, back); err != nil {
		return restore(l.Tab, anchor, away, err)
	}
	return herdr.Call("layout.set_split_ratio", map[string]any{"tab_id": l.Tab, "path": []bool{}, "ratio": 1 - chatShare}, nil)
}

// rebuild recreates a subtree whose lead pane is in place: the second child's
// lead splits the first child's, then each child is rebuilt in its own cell.
func rebuild(n *node, back func(p, target, direction string, ratio float64) error) error {
	if n.Type == "pane" {
		return nil
	}
	if err := back(n.Second.lead(), n.First.lead(), n.Direction, n.Ratio); err != nil {
		return err
	}
	if err := rebuild(n.First, back); err != nil {
		return err
	}
	return rebuild(n.Second, back)
}

// restore brings panes left in the holding tab back beside anchor, unarranged,
// so a failed dock never loses one.
func restore(tab, anchor string, away map[string]bool, cause error) error {
	for p := range away {
		_, _ = moveTo(p, map[string]any{"type": "tab", "tab_id": tab, "target_pane_id": anchor, "split": "right"})
	}
	return fmt.Errorf("dock: %w", cause)
}
