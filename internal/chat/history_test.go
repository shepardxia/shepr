package chat

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestReadHistoryWhileComposing(t *testing.T) {
	m := newModel(newRoom())
	for i := range 20 {
		m.c.record(message{author: "fen", text: fmt.Sprintf("message %02d %s", i, strings.Repeat("word ", 8))})
	}
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 12})
	if m.history.reading {
		t.Fatal("room did not open on the latest post")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyPgUp})
	m.Update(tea.PasteMsg{Content: "draft\nsecond line"})
	before := strings.TrimSpace(ansi.Strip(m.history.page))
	reply := make(chan postReply, 1)
	m.Update(postMsg{message{pane: "w1:p2", text: "new post while reading"}, reply})
	if result := <-reply; result.Error != "" {
		t.Fatal(result.Error)
	}
	if strings.TrimSpace(ansi.Strip(m.history.page)) != before {
		t.Fatal("incoming post moved the reader")
	}
	m.Update(tea.WindowSizeMsg{Width: 27, Height: 10})
	view := m.View()
	text := ansi.Strip(view.Content)
	if !view.AltScreen || strings.Count(text, "rook") != 1 || strings.Count(text, "draft") != 1 || strings.Count(text, "\n") != 9 {
		t.Fatalf("transcript and draft must share exactly one frame:\n%s", text)
	}
	if view.Cursor == nil || view.Cursor.Y != 9 {
		t.Fatalf("composer cursor after reflow: %v", view.Cursor)
	}
	for m.history.reading {
		m.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	}
	if !strings.Contains(ansi.Strip(m.history.page), "new post while reading") || m.input.Value() != "draft\nsecond line" {
		t.Fatal("latest message or unsent draft was lost")
	}
}

func TestHistoryLaysOutThePageOnResize(t *testing.T) {
	m := newModel(newChat("room", "chat"))
	for i := range logSize {
		m.c.note(fmt.Sprintf("record %d", i))
	}
	for _, width := range []int{30, 95, 42} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 10})
		if len(m.history.cache) > 10 || !strings.Contains(m.View().Content, "record 999") {
			t.Fatal("resizing a page should only require its visible records")
		}
	}
}

func TestEquationPlacementInFrame(t *testing.T) {
	m := newModel(newChat("room", "chat"))
	m.math = paneMath{graphics: true, cellW: 12, cellH: 27}
	m.c.record(message{author: "fen", text: `Rules with **$B_\beta$** in prose.`})
	var old int
	for _, width := range []int{80, 31} {
		_, send := m.Update(tea.WindowSizeMsg{Width: width, Height: 6})
		payload := send().(tea.RawMsg).Msg.(string)
		id := m.history.cache[0].imageIDs[0]
		frame := m.View().Content
		color := fmt.Sprintf("38;2;%d;%d;%dm", id>>16, (id>>8)&255, id&255)
		if strings.Contains(frame, "\x1b_G") || !strings.Contains(frame, color) || !strings.Contains(payload, fmt.Sprintf("i=%d", id)) {
			t.Fatal("equation upload and visible cells disagree")
		}
		if old != 0 && !strings.Contains(payload, fmt.Sprintf("d=I,i=%d", old)) {
			t.Fatal("old placement survived reflow")
		}
		old = id
	}
}

func TestPagingAcrossRecords(t *testing.T) {
	// A flat slice is the reference for paging; the UI only renders a window.
	records := [][]string{{"a"}, {"b", "c", "d", "e", "f"}, {"g", "h"}, {"i", "j", "k", "l"}, {"m"}}
	var flat []string
	for _, rows := range records {
		flat = append(flat, rows...)
	}
	for height := 1; height < len(flat); height++ {
		h := history{}
		end := len(flat)
		for _, scroll := range []int{0, -height, -3, -height, -100, 1, 2, height, 50, -1, 0} {
			h.scroll = scroll
			got := strings.Join(h.visible(0, len(records)-1, height, func(i int) []string { return records[i] }), "\n")
			end = max(height, min(len(flat), end+scroll))
			want := strings.Join(flat[end-height:end], "\n")
			if got != want || h.reading != (end < len(flat)) {
				t.Fatalf("height %d, scroll %d: got %q, want %q", height, scroll, got, want)
			}
		}
	}
}
