package chat

import (
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestReadHistoryWhileComposing(t *testing.T) {
	m := newModel(&chat{})
	for i := range 18 {
		m.c.publish(message{author: "fen", text: fmt.Sprintf("message %d", i)})
	}
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 18})
	m.Update(tea.KeyPressMsg{Code: tea.KeyPgUp})
	m.Update(tea.PasteMsg{Content: "draft\nsecond line"})
	before := m.View().Content
	m.c.publish(message{author: "fen", text: "Latest result\n\nRun | Log-score\nv35 | −4.77\nv36 | $x_i$"})
	m.Update(tea.WindowSizeMsg{Width: 64, Height: 18})
	if after := m.View().Content; after != before || strings.Contains(after, "Latest result") {
		t.Fatal("a new post moved the reader or changed the draft")
	}
	m.Update(tea.WindowSizeMsg{Width: 14, Height: 24})
	for range 8 {
		m.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	}
	screen := ansi.Strip(m.View().Content)
	for _, want := range []string{"Latest result", "Run: v35", "Run: v36", "−4.77", "$x_i$", "draft", "second line"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("missing %q after resize and scroll:\n%s", want, screen)
		}
	}
	if lipgloss.Width(screen) > 14 {
		t.Fatalf("text exceeds pane width:\n%s", screen)
	}
}

// Compare the two colored terms in the image sent to the terminal. Both
// the typeface and the amount of space between the columns can change.
func TestAlignedEquation(t *testing.T) {
	source := `$$\begin{aligned}{\color{red}A_\alpha \to B_\alpha} && c\in E \\ S && {\color{blue}D_i \in X}\end{aligned}$$`
	var wire, data strings.Builder
	new(chat).render(message{text: source}, 80, displayOptions{graphics: true, cellW: 12, cellH: 27}, &wire)
	for chunk := range strings.SplitSeq(wire.String(), "\x1b\\") {
		if _, payload, ok := strings.Cut(chunk, ";"); ok {
			data.WriteString(payload)
		}
	}
	img, err := png.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(data.String())))
	if err != nil {
		t.Fatal(err)
	}
	var red, blue image.Rectangle
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			r, _, b, _ := img.At(x, y).RGBA()
			pixel := image.Rect(x, y, x+1, y+1)
			if r > b {
				red = red.Union(pixel)
			} else if b > r {
				blue = blue.Union(pixel)
			}
		}
	}
	if red.Empty() || blue.Empty() || red.Max.X > blue.Min.X || red.Max.Y > blue.Min.Y {
		t.Fatalf("expected separate columns and rows, got red %v and blue %v", red, blue)
	}
}
