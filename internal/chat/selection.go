package chat

import (
	"image"
	"maps"
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
)

// Snapshot cell positions and equation sources together when the drag starts.
type textDrag struct {
	lines      []uv.Line
	equations  map[int]string
	start, end image.Point
}

func newTextDrag(frame string, x, y int, cache map[int]renderedMessage) *textDrag {
	d := &textDrag{lines: uv.NewStyledString(frame + "\n").Lines(ansi.GraphemeWidth), equations: make(map[int]string)}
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

func (d *textDrag) word() string {
	line := d.lines[d.start.Y]
	for i, x := 0, 0; i < len(line); i++ {
		next := x + line[i].Width
		if x <= d.start.X && d.start.X < next && strings.TrimSpace(line[i].Content) != "" {
			left, right := i, i+1
			for left > 0 && strings.TrimSpace(line[left-1].Content) != "" {
				left--
			}
			for right < len(line) && strings.TrimSpace(line[right].Content) != "" {
				right++
			}
			return d.text(line[left:right], make(map[int]bool))
		}
		x = next
	}
	return ""
}

func (d *textDrag) selection() (frame, text string) {
	a, b := d.start, d.end
	if a.Y > b.Y || a.Y == b.Y && a.X > b.X {
		a, b = b, a
	}
	rows := make([]string, len(d.lines))
	var selected []string
	seen := make(map[int]bool)
	for y, line := range d.lines {
		if a != b && y >= a.Y && y <= b.Y {
			first, last := len(line), len(line)
			for i, x := 0, 0; i < len(line); i++ {
				next := x + line[i].Width
				if (y != a.Y || next > a.X) && (y != b.Y || x <= b.X) {
					first = min(i, first)
					last = i + 1
				}
				x = next
			}
			part := line[first:last]
			if s := d.text(part, seen); s != "" || len(part) == 0 {
				selected = append(selected, s)
			}
			line = append(uv.Line(nil), line...)
			for i := first; i < last; i++ {
				line[i].Style.Attrs |= uv.AttrReverse
			}
		}
		rows[y] = line.Render()
	}
	return strings.Join(rows, "\n"), strings.Join(selected, "\n")
}

func (d *textDrag) text(cells uv.Line, seen map[int]bool) string {
	var out strings.Builder
	for _, cell := range cells {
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
	return out.String()
}
