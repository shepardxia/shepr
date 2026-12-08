package chat

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Drive the normal UI entry point, including layout results posted by workers.
func screenEvent(m *model, msg tea.Msg) {
	_, cmd := m.Update(msg)
	if cmd == nil {
		return
	}
	switch next := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range next {
			if result, ok := c().(layoutBatch); ok {
				screenEvent(m, result)
			}
		}
	case layoutBatch:
		screenEvent(m, next)
	}
}

func TestReadHistoryWhileComposing(t *testing.T) {
	m := newModel(newChat("room", "chat"))
	for i := range 20 {
		m.c.record(message{author: "fen", text: fmt.Sprintf("message %02d %s", i, strings.Repeat("word ", 8))})
	}
	screenEvent(m, tea.WindowSizeMsg{Width: 60, Height: 12})
	if !m.history.AtBottom() {
		t.Fatal("room did not open on the latest post")
	}
	screenEvent(m, tea.KeyPressMsg{Code: tea.KeyPgUp})
	screenEvent(m, tea.PasteMsg{Content: "draft\nsecond line"})
	before := strings.TrimSpace(ansi.Strip(m.history.View()))
	screenEvent(m, message{author: "fen", text: "new post while reading"})
	if strings.TrimSpace(ansi.Strip(m.history.View())) != before {
		t.Fatal("incoming post moved the reader")
	}
	screenEvent(m, tea.WindowSizeMsg{Width: 27, Height: 10})
	view := m.View()
	text := ansi.Strip(view.Content)
	if !view.AltScreen || strings.Count(text, "no agents in the room") != 1 || strings.Count(text, "draft") != 1 || strings.Count(text, "\n") != 9 {
		t.Fatalf("transcript and draft must share exactly one frame:\n%s", text)
	}
	if view.Cursor == nil || view.Cursor.Y != 9 {
		t.Fatalf("composer cursor after reflow: %v", view.Cursor)
	}
	for !m.history.AtBottom() {
		screenEvent(m, tea.KeyPressMsg{Code: tea.KeyPgDown})
	}
	if !strings.Contains(ansi.Strip(m.history.View()), "new post while reading") || m.input.Value() != "draft\nsecond line" {
		t.Fatal("latest message or unsent draft was lost")
	}
}

func TestResizeDuringLayout(t *testing.T) {
	m := newModel(newChat("room", "chat"))
	m.c.note("first")
	_, cmd := m.Update(tea.WindowSizeMsg{Width: 22, Height: 8})
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 8})
	m.c.note("second")
	screenEvent(m, cmd())
	if m.history.width != 60 || len(m.history.blocks) != 2 || !strings.Contains(m.history.GetContent(), "second") {
		t.Fatal("older layout won a resize race")
	}
}

func TestEquationPlacementInFrame(t *testing.T) {
	m := newModel(newChat("room", "chat"))
	m.math = paneMath{graphics: true, cellW: 12, cellH: 27}
	m.c.record(message{author: "fen", text: `Rules with **$B_\beta$** in prose.`})
	var old int
	for _, w := range []int{80, 31} {
		_, work := m.Update(tea.WindowSizeMsg{Width: w, Height: 6})
		layout := work().(layoutBatch)
		pic := layout.blocks[0].pictures[0]
		_, send := m.Update(layout)
		payload := send().(tea.RawMsg).Msg.(string)
		frame := m.View().Content
		color := fmt.Sprintf("\x1b[38;2;%d;%d;%dm", pic.id>>16, (pic.id>>8)&255, pic.id&255)
		// A bold span can combine weight and foreground into one SGR.
		if strings.Contains(frame, "\x1b_G") || !strings.Contains(frame, color[2:]) || !strings.Contains(payload, fmt.Sprintf("i=%d", pic.id)) {
			t.Fatal("cell colors and the out-of-band equation transfer must reference the same image")
		}
		if old != 0 && !strings.Contains(payload, fmt.Sprintf("d=I,i=%d", old)) {
			t.Fatal("old placement survived reflow")
		}
		old = pic.id
	}
}
