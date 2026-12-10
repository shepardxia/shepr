package chat

import (
	"errors"
	"path/filepath"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/atotto/clipboard"
)

// A draft can have one pending paste. Its identity also rejects results
// arriving after Ctrl+C has cleared the draft.
type pendingPaste struct{ sendWhenReady bool }

type pasteResult struct {
	request *pendingPaste
	image   attachment
	paste   string
	err     error
}

func (m *model) pasteClipboard() tea.Cmd {
	if m.loading != nil {
		return nil
	}
	request := &pendingPaste{}
	m.loading = request
	dir := m.c.dir
	return func() tea.Msg {
		result := pasteResult{request: request}
		result.image, result.err = clipboardImage(dir)
		if errors.Is(result.err, errNoClipboardImage) {
			result.paste, result.err = clipboard.ReadAll()
		}
		return result
	}
}

func (m *model) pasteText(content string) tea.Cmd {
	content = plainText(content)
	if filepath.IsAbs(content) && !strings.HasPrefix(content, "//") && !strings.ContainsFunc(content, unicode.IsSpace) {
		line := []rune(strings.Split(m.input.Value(), "\n")[m.input.Line()])
		col := min(m.input.Column(), len(line))
		if col > 0 {
			prev := line[col-1]
			if unicode.IsLetter(prev) || unicode.IsNumber(prev) || strings.ContainsRune(".,;:!?", prev) {
				content = " " + content
			}
		}
		if col < len(line) && (unicode.IsLetter(line[col]) || unicode.IsNumber(line[col])) {
			content += " "
		}
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(tea.PasteMsg{Content: content})
	return cmd
}

func (m *model) finishPaste(result pasteResult) tea.Cmd {
	if result.request != m.loading {
		return nil
	}
	m.loading = nil
	if result.err != nil {
		m.c.note(result.err.Error())
		return nil
	}
	var cmd tea.Cmd
	if result.image.path != "" {
		m.images = append(m.images, result.image)
	} else {
		cmd = m.pasteText(result.paste)
	}
	if result.request.sendWhenReady {
		return tea.Batch(cmd, m.submit())
	}
	return cmd
}

func (m *model) add(arg string) tea.Cmd {
	if m.pending != "" {
		m.c.note("an agent is already starting")
		return nil
	}
	cmd := m.c.add(arg)
	if cmd != nil {
		m.pending = "/add " + arg + " …"
	}
	return cmd
}
