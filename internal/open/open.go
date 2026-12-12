// Package open is the open action: it focuses the tab's chat pane, or opens
// one and docks it across the bottom of the tab.
package open

import (
	"errors"
	"os"

	"github.com/shepardxia/shepr/internal/herdr"
)

// chatTitle is the [[panes]] title in herdr-plugin.toml, which herdr shows as
// the pane's label.
const chatTitle = "shepr chat"

type layout struct {
	Workspace string `json:"workspace_id"`
	Tab       string `json:"tab_id"`
	Zoomed    bool   `json:"zoomed"`
	Focused   string `json:"focused_pane_id"`
	Root      *node  `json:"root"`
}

func Run() error {
	tab := os.Getenv("HERDR_TAB_ID")
	if tab == "" {
		return errors.New("shepr open runs as a herdr action inside a tab")
	}
	var snapshot struct{ Layout layout }
	if err := herdr.Call("layout.export", map[string]any{"tab_id": tab}, &snapshot); err != nil {
		return err
	}
	l := snapshot.Layout
	if l.Root == nil {
		return errors.New("missing tab layout")
	}
	panes := l.Root.panes()
	for _, pane := range panes {
		if pane.Label == chatTitle {
			return focus(pane.PaneID)
		}
	}
	target := panes[0].PaneID
	if l.Zoomed {
		target = l.Focused
	}
	params := map[string]any{
		"plugin_id": "shepr", "entrypoint": "chat", "placement": "split",
		"target_pane_id": target, "direction": "down", "focus": false,
	}
	var out struct {
		PluginPane struct {
			Pane herdr.Pane `json:"pane"`
		} `json:"plugin_pane"`
	}
	if err := herdr.Call("plugin.pane.open", params, &out); err != nil {
		return err
	}
	if !l.Zoomed {
		if err := l.dock(panes); err != nil {
			return err
		}
	}
	return focus(out.PluginPane.Pane.PaneID)
}

func focus(id string) error {
	return herdr.Call("plugin.pane.focus", map[string]any{"pane_id": id}, nil)
}
