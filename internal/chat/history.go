package chat

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// A batch covers consecutive records in chat.transcript. first is its absolute
// position, so trimming the room's history never changes a message's identity.
type layoutBatch struct {
	paneLayout
	first  uint64
	blocks []renderedMessage
}

type history struct {
	viewport.Model
	layoutBatch
	working bool
}

func (m *model) reflow() tea.Cmd {
	h := &m.history
	height := max(0, m.height-1-m.input.Height())
	if h.Width() != m.width || h.Height() != height {
		bottom := h.AtBottom()
		h.SetWidth(m.width)
		h.SetHeight(height)
		if bottom || h.PastBottom() {
			h.GotoBottom()
		}
	}
	if m.width <= 0 || h.working || len(m.c.transcript) == 0 {
		return nil
	}
	d := paneLayout{m.width, m.math, m.c.dir}
	base := m.c.revision - uint64(len(m.c.transcript))
	first := base
	if h.paneLayout == d {
		first = max(base, h.first+uint64(len(h.blocks)))
	}
	if first == m.c.revision {
		return nil
	}
	records := slices.Clone(m.c.transcript[first-base:])
	styles := m.c.styles()
	h.working = true
	return func() tea.Msg {
		result := layoutBatch{paneLayout: d, first: first, blocks: make([]renderedMessage, len(records))}
		for i, msg := range records {
			result.blocks[i] = d.render(msg, styles)
		}
		return result
	}
}

func (m *model) install(b layoutBatch) tea.Cmd {
	h := &m.history
	h.working = false
	if b.width != m.width || b.math != m.math {
		return nil
	}
	bottom := h.AtBottom()
	anchor, row := h.first, h.YOffset()
	for _, block := range h.blocks {
		if row < len(block.lines)+1 {
			break
		}
		row -= len(block.lines) + 1
		anchor++
	}

	var graphics strings.Builder
	base := m.c.revision - uint64(len(m.c.transcript))
	drop := min(base-h.first, uint64(len(h.blocks)))
	if b.paneLayout != h.paneLayout {
		drop = uint64(len(h.blocks))
	}
	for _, old := range h.blocks[:drop] {
		for _, pic := range old.pictures {
			graphics.WriteString(ansi.KittyGraphics(nil, "a=d", "d=I", fmt.Sprintf("i=%d", pic.id), "q=2"))
		}
	}
	h.blocks = h.blocks[drop:]
	if base > b.first {
		b.blocks = b.blocks[min(base-b.first, uint64(len(b.blocks))):]
	}
	for _, block := range b.blocks {
		for i, pic := range block.pictures {
			graphics.WriteString(pic.upload)
			block.pictures[i].upload = ""
		}
	}
	h.blocks = append(h.blocks, b.blocks...)
	h.paneLayout, h.first = b.paneLayout, base
	var lines []string
	offset := 0
	for i, block := range h.blocks {
		if i > 0 {
			lines = append(lines, "")
		}
		if h.first+uint64(i) == anchor {
			offset = len(lines) + min(row, len(block.lines))
		}
		lines = append(lines, block.lines...)
	}
	h.SetContentLines(lines)
	if bottom {
		h.GotoBottom()
	} else {
		h.SetYOffset(offset)
	}
	if graphics.Len() > 0 {
		return tea.Raw(graphics.String())
	}
	return nil
}
