package chat

import (
	"net/url"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

// Recognize a bare absolute path before Markdown can interpret its punctuation.
// Backticks or a Markdown link delimit paths containing spaces.
type pathParser struct{}

func (pathParser) Trigger() []byte { return []byte{'/'} }
func (pathParser) Parse(_ ast.Node, r text.Reader, pc parser.Context) ast.Node {
	if pc.IsInLinkLabel() || !unicode.IsSpace(r.PrecendingCharacter()) {
		return nil
	}
	line, seg := r.PeekLine()
	path := strings.TrimRight(string(line), " \t\r\n")
	if i := strings.IndexFunc(path, unicode.IsSpace); i >= 0 {
		path = path[:i]
	}
	if r.LineOffset() != 0 {
		path = strings.TrimRight(path, ".,;:!?")
	}
	if len(path) < 2 || path[1] == '/' || path[1] == ' ' {
		return nil
	}
	r.Advance(len(path))
	return ast.NewAutoLink(ast.AutoLinkURL, ast.NewTextSegment(seg.WithStop(seg.Start+len(path))))
}

func fileLink(label, path string) string {
	uri := (&url.URL{Scheme: "file", Path: path}).String()
	return ansi.SetHyperlink(uri) + lipgloss.NewStyle().Underline(true).Render(label) + ansi.ResetHyperlink()
}

// Read the link on the clicked cell of the same rendered frame used for selection.
func (d *textDrag) fileAtClick() string {
	lines := uv.NewStyledString(d.lines[d.start.Y]).Lines(ansi.GraphemeWidth)
	if len(lines) == 0 {
		return ""
	}
	x := d.start.X
	for _, cell := range lines[0] {
		if x < cell.Width {
			u, err := url.Parse(cell.Link.URL)
			if err == nil && u.Scheme == "file" && u.Host == "" && filepath.IsAbs(u.Path) && !strings.ContainsFunc(u.Path, unicode.IsControl) {
				return u.Path
			}
			break
		}
		x -= cell.Width
	}
	return ""
}

func openFile(path string) tea.Cmd {
	return func() tea.Msg {
		opener := "xdg-open"
		if runtime.GOOS == "darwin" {
			opener = "open"
		}
		if err := exec.Command(opener, path).Run(); err != nil {
			return fileOpenError("Could not open " + path + ": " + err.Error())
		}
		return nil
	}
}

type fileOpenError string
