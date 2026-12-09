package chat

import (
	"net/url"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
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

func fileLink(path string) string {
	uri := (&url.URL{Scheme: "file", Path: path}).String()
	// Herdr can strip OSC 8 metadata. Keep the scheme in the visible address
	// so the outer terminal can still identify it as a local file.
	return ansi.SetHyperlink(uri) + lipgloss.NewStyle().Underline(true).Render(uri) + ansi.ResetHyperlink()
}
