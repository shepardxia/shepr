package chat

import (
	"image"
	"maps"
	"regexp"
	"strings"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
)

// A drag selects cells from the frame where it started, even if a post arrives.
type textDrag struct {
	lines      []string
	equations  map[int]string
	start, end image.Point
}

func newTextDrag(frame string, x, y int, cache map[int]renderedMessage) *textDrag {
	d := &textDrag{lines: strings.Split(frame, "\n")}
	d.equations = make(map[int]string)
	for _, block := range cache {
		maps.Copy(d.equations, block.equations)
	}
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
			left := ansi.StringWidth(line[:span[0]])
			right := left + ansi.StringWidth(line[span[0]:span[1]])
			word, _ := d.copyRow(ansi.Cut(d.lines[d.start.Y], left, right), make(map[int]bool))
			return word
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
	seen := make(map[int]bool)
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
		if value, keep := d.copyRow(part, seen); keep {
			selected = append(selected, value)
		}
		lines[row] = ansi.Cut(line, 0, left) + lipgloss.NewStyle().Reverse(true).Render(part) + ansi.Cut(line, right, width)
	}
	return strings.Join(lines, "\n"), strings.Join(selected, "\n")
}

// Each Kitty placeholder carries its image ID in its foreground color.
// A drag over any part of an equation copies its TeX once, even across rows.
func (d *textDrag) copyRow(part string, seen map[int]bool) (string, bool) {
	if !strings.ContainsRune(part, kitty.Placeholder) {
		return ansi.Strip(part), true
	}
	var out strings.Builder
	for _, line := range uv.NewStyledString(part).Lines(ansi.GraphemeWidth) {
		for _, cell := range line {
			if strings.HasPrefix(cell.Content, string(kitty.Placeholder)) && cell.Style.Fg != nil {
				r, g, b, _ := cell.Style.Fg.RGBA()
				id := int(r>>8)<<16 | int(g>>8)<<8 | int(b>>8)
				if tex, ok := d.equations[id]; ok {
					if !seen[id] {
						out.WriteString(tex)
						seen[id] = true
					}
					continue
				}
			}
			out.WriteString(cell.Content)
		}
	}
	return out.String(), out.Len() > 0
}
