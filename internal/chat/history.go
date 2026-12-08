package chat

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

type history struct {
	message, row  int // end of the visible page, in transcript coordinates
	reading       bool
	scroll        int
	width, height int
	math          paneMath
	next          int
	page          string
	cache         map[int]renderedMessage
}

func (m *model) reflow() tea.Cmd {
	h := &m.history
	height := max(0, m.height-1-m.input.Height())
	if m.width < 1 {
		height = 0
	}
	first := m.c.firstMessage
	next := first + len(m.c.transcript)
	sameSize := h.width == m.width && h.math == m.math
	if sameSize && h.scroll == 0 && h.height == height && h.next == next {
		return nil
	}
	visited := make(map[int]renderedMessage)
	var graphics strings.Builder
	lines := func(id int) []string {
		if b, ok := visited[id]; ok {
			return b.lines
		}
		b, ok := h.cache[id]
		if !sameSize || !ok {
			b = m.c.render(m.c.transcript[id-first], m.width, m.math)
			// A glyph can itself be wider than a very narrow pane.
			for i, line := range b.lines {
				b.lines[i] = ansi.Truncate(line, m.width, "…")
			}
			b.lines = append([]string{""}, b.lines...)
			for i, pic := range b.pictures {
				graphics.WriteString(pic.upload)
				b.pictures[i].upload = ""
			}
		}
		visited[id] = b
		return b.lines
	}
	h.page = h.visible(first, next-1, height, lines)
	for id, block := range h.cache {
		if _, ok := visited[id]; sameSize && ok {
			continue
		}
		for _, pic := range block.pictures {
			graphics.WriteString(ansi.KittyGraphics(nil, "a=d", "d=I", fmt.Sprintf("i=%d", pic.id), "q=2"))
		}
	}
	h.width, h.height = m.width, height
	h.math, h.next = m.math, next
	h.cache, h.scroll = visited, 0
	if graphics.Len() > 0 {
		return tea.Raw(graphics.String())
	}
	return nil
}

// Seek from the last visible row, then collect one screen. Message IDs stay
// stable when old records expire, so new arrivals do not move a reader.
func (h *history) visible(first, last, height int, lines func(int) []string) string {
	var page []string
	if height > 0 && first <= last {
		id := max(first, min(last, h.message))
		end := 0
		if h.reading {
			end = min(h.row, len(lines(id)))
		} else {
			id = last
			end = len(lines(id))
		}
		end += h.scroll
		for id < last && end > len(lines(id)) {
			end -= len(lines(id))
			id++
		}
		end = min(end, len(lines(id)))
		// Include just enough earlier messages to fill the page. At the very
		// beginning, extend forwards to fill the first page instead.
		for end < height && id > first {
			id--
			end += len(lines(id))
		}
		end = max(height, end)
		for skip := end - height; id <= last; id++ {
			block := lines(id)
			take := min(end, len(block))
			page = append(page, block[min(skip, take):take]...)
			h.message, h.row = id, take
			if take == end {
				break
			}
			end -= take
			skip = max(0, skip-take)
		}
		h.reading = h.message < last || h.row < len(lines(last))
	}
	return strings.Join(page, "\n") + strings.Repeat("\n", max(0, height-max(1, len(page))))
}
