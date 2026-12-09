package chat

import (
	"image"
	"regexp"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// A drag selects cells from the frame where it started, even if a post arrives.
type textDrag struct {
	lines      []string
	start, end image.Point
}

func newTextDrag(frame string, x, y int) *textDrag {
	d := &textDrag{lines: strings.Split(frame, "\n")}
	d.move(x, y)
	d.start = d.end
	return d
}

func (d *textDrag) move(x, y int) {
	d.end = image.Pt(max(0, x), min(max(0, y), len(d.lines)-1))
}

var token = regexp.MustCompile(`\S+`)

func (d *textDrag) word() string {
	line := ansi.Strip(d.lines[d.start.Y])
	offset := len(ansi.Truncate(line, d.start.X, ""))
	for _, span := range token.FindAllStringIndex(line, -1) {
		if span[0] <= offset && offset < span[1] {
			return line[span[0]:span[1]]
		}
	}
	return ""
}

func (d *textDrag) selection() (frame, text string) {
	a, b := d.start, d.end
	if a == b {
		return strings.Join(d.lines, "\n"), ""
	}
	if a.Y > b.Y || (a.Y == b.Y && a.X > b.X) {
		a, b = b, a
	}
	lines := append([]string(nil), d.lines...)
	var selected []string
	for row := a.Y; row <= b.Y; row++ {
		line := lines[row]
		width := ansi.StringWidth(line)
		left, right := 0, width
		if row == a.Y {
			left = ansi.StringWidth(ansi.Truncate(line, a.X, ""))
		}
		if row == b.Y {
			right = min(b.X+1, width)
			if ansi.StringWidth(ansi.Truncate(line, right, "")) < right {
				right++ // Include the rest of a wide grapheme.
			}
		}
		part := ansi.Cut(line, left, right)
		selected = append(selected, ansi.Strip(part))
		lines[row] = ansi.Cut(line, 0, left) + lipgloss.NewStyle().Reverse(true).Render(part) + ansi.Cut(line, right, width)
	}
	return strings.Join(lines, "\n"), strings.Join(selected, "\n")
}
