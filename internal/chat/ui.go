package chat

import (
	"fmt"
	"image/color"
	"slices"
	"strings"
	"time"
	"unicode"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/shepardxia/shepr/internal/herdr"
)

const addUsage = "/add <kind|name>"
const kickUsage = "/kick <name>"

const roomHelp = addUsage + `     start an agent here or bring a live agent into the room
` + kickUsage + `         remove an agent from the room and keep it running
/help                list commands and keys
@one @two            send to each named member once
ctrl+v               paste an image or text from the clipboard
ctrl+c               clear the draft or quit an empty draft
tab                  complete a name or command
up / down            move through the draft or recall sent messages at its ends
wheel                scroll the chat by one line
pgup / pgdn          scroll the chat
f2                   toggle message source for copying
shift+enter          new line (also alt+enter or ctrl+j)
//help               send /help as text`

func (c *chat) memberNames() []string {
	var out []string
	for _, a := range c.members() {
		out = append(out, a.Handle())
	}
	return out
}

// addable is what /add takes: live agents outside the room, then the kinds of
// agent running anywhere.
func (c *chat) addable() []string {
	var names, kinds []string
	seen := map[string]bool{}
	for _, a := range c.agents {
		if !a.member {
			names = append(names, a.info.Handle())
		}
		if !seen[a.info.Kind] {
			seen[a.info.Kind] = true
			kinds = append(kinds, a.info.Kind)
		}
	}
	slices.Sort(names)
	slices.Sort(kinds)
	return append(names, kinds...)
}

type model struct {
	c           *chat
	width       int
	height      int
	input       textarea.Model
	sent        []string // what the human sent, oldest first
	recall      int      // index into sent while recalling, len(sent) otherwise
	draft       string   // the unsent text recalling set aside
	display     displayOptions
	history     history
	drag        *textDrag
	lastClick   tea.Mouse
	lastClickAt time.Time
	images      []attachment
	loading     *pendingPaste
	pending     string // a command under way, shown until its result arrives
}

// doneMsg is a command's result.
type doneMsg string

func newModel(c *chat) *model {
	in := textarea.New()
	in.Prompt = "› "
	in.Placeholder = "message the room · @name directs · /help"
	in.ShowLineNumbers = false
	in.DynamicHeight = true
	in.MaxWidth = 0
	in.MaxHeight = 8
	in.MaxContentHeight = 10000
	in.KeyMap.InsertNewline.SetKeys("shift+enter", "alt+enter", "ctrl+j")
	in.KeyMap.LineStart.SetKeys("home", "ctrl+a", "meta+left")
	in.KeyMap.LineEnd.SetKeys("end", "ctrl+e", "meta+right")
	styles := textarea.DefaultDarkStyles()
	styles.Focused.CursorLine = lipgloss.NewStyle()
	in.SetStyles(styles)
	in.SetVirtualCursor(false)
	in.Focus()
	return &model{c: c, input: in}
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(pollRoster, tea.RequestForegroundColor, tea.Raw(mathGraphicsQuery+ansi.WindowOp(16)))
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := m.handle(msg)
	return m, tea.Batch(append(m.c.dispatch(), cmd, m.reflow())...)
}

func (m *model) handle(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case uv.KittyGraphicsEvent:
		if msg.Options.ID == mathQueryID {
			m.display.graphics = string(msg.Payload) == "OK"
			if m.display.graphics {
				return func() tea.Msg { return tea.ColorProfileMsg{Profile: colorprofile.TrueColor} }
			}
		}
		return nil
	case uv.CellSizeEvent:
		if msg.Width > 0 && msg.Width <= 256 && msg.Height > 0 && msg.Height <= 256 {
			m.display.cellW, m.display.cellH = msg.Width, msg.Height
		}
		return nil
	case tea.ForegroundColorMsg:
		if msg.Color != nil {
			m.display.ink = color.NRGBAModel.Convert(msg.Color).(color.NRGBA)
		}
		return nil
	case postMsg:
		msg.reply <- m.c.acceptPost(msg.message)
		return nil
	case rosterMsg:
		if msg.err == nil {
			m.c.syncRoster(msg.agents)
		}
		return tea.Tick(pollGap, func(time.Time) tea.Msg { return pollRoster() })
	case deliveredMsg:
		m.c.delivered(msg)
		return nil
	case fileOpenError:
		m.c.note(string(msg))
		return nil
	case doneMsg:
		m.pending = ""
		m.c.note(string(msg))
		return nil
	case tea.WindowSizeMsg:
		m.drag = nil
		m.width, m.height = msg.Width, msg.Height
		m.input.MaxHeight = max(1, min(8, m.height-1))
		m.input.SetWidth(max(m.width, 1))
		return nil
	case pasteResult:
		return m.finishPaste(msg)
	case tea.PasteMsg:
		if m.loading != nil {
			m.loading.sendWhenReady = false
		}
		return m.pasteText(msg.Content)
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			m.drag = nil
			m.drag = newTextDrag(m.View().Content, msg.X, msg.Y)
		}
		return nil
	case tea.MouseMotionMsg:
		if m.drag != nil {
			m.drag.move(msg.X, msg.Y)
		}
		return nil
	case tea.MouseReleaseMsg:
		if drag := m.drag; drag != nil && msg.Button == tea.MouseLeft {
			m.drag = nil
			drag.move(msg.X, msg.Y)
			if _, text := drag.selection(); text != "" {
				m.lastClickAt = time.Time{}
				return tea.SetClipboard(text)
			}
			if drag.start == drag.end && msg.Y < m.history.height {
				if path := drag.fileAtClick(); path != "" {
					return openFile(path)
				}
			}
			if drag.start == drag.end && m.lastClick == msg.Mouse() && time.Since(m.lastClickAt) < 400*time.Millisecond {
				m.lastClickAt = time.Time{}
				if word := drag.word(); word != "" {
					return tea.SetClipboard(word)
				}
			} else {
				m.lastClick, m.lastClickAt = msg.Mouse(), time.Now()
			}
		}
		return nil
	case tea.MouseWheelMsg:
		m.drag = nil
		switch msg.Button {
		case tea.MouseWheelUp:
			m.history.scroll = -1
		case tea.MouseWheelDown:
			m.history.scroll = 1
		}
		return nil
	case tea.KeyPressMsg:
		m.drag = nil
		switch msg.String() {
		case "pgup":
			m.history.scroll = -m.history.height
			return nil
		case "pgdown":
			m.history.scroll = m.history.height
			return nil
		}
		if m.loading != nil {
			m.loading.sendWhenReady = false
		}
		switch msg.String() {
		case "f2":
			m.display.source = !m.display.source
			return nil
		case "ctrl+v":
			return m.pasteClipboard()
		case "ctrl+c", "ctrl+d":
			if m.input.Value() == "" && len(m.images) == 0 && m.loading == nil {
				return tea.Quit
			}
			if msg.String() == "ctrl+c" {
				m.input.Reset()
				m.images, m.loading = nil, nil
				return nil
			}
		case "enter":
			return m.submit()
		case "tab":
			if suffix, hint := m.completion(); hint != "" {
				if suffix != "" {
					m.input.InsertString(suffix)
				}
				return nil
			}
		case "up":
			// Line counts explicit newlines; RowOffset also accounts for
			// wrapping, so a long paragraph still gets normal cursor movement.
			if m.input.Line() == 0 && m.input.LineInfo().RowOffset == 0 && m.recall > 0 {
				if m.recall == len(m.sent) {
					m.draft = m.input.Value()
				}
				m.recall--
				m.input.SetValue(m.sent[m.recall])
				return nil
			}
		case "down":
			line := m.input.LineInfo()
			if m.input.Line() == m.input.LineCount()-1 && line.RowOffset == line.Height-1 && m.recall < len(m.sent) {
				m.recall++
				if m.recall == len(m.sent) {
					m.input.SetValue(m.draft)
				} else {
					m.input.SetValue(m.sent[m.recall])
				}
				return nil
			}
		}
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return cmd
}

// submit sends the input box as a message, or runs it as a command.
func (m *model) submit() tea.Cmd {
	text := plainText(m.input.Value())
	trimmed := strings.TrimSpace(text)
	if m.loading != nil {
		m.loading.sendWhenReady = true
		return nil
	}
	if trimmed == "" && len(m.images) == 0 {
		return nil
	}
	name, arg, _ := strings.Cut(trimmed, " ")
	arg = strings.TrimSpace(arg)
	var cmd tea.Cmd
	switch name {
	case "/add":
		if arg == "" {
			m.c.note("usage: " + addUsage)
			return nil
		}
		cmd = m.add(arg)
	case "/kick":
		if arg == "" {
			m.c.note("usage: " + kickUsage)
			return nil
		}
		m.c.kick(arg)
	case "/help":
		m.c.note(roomHelp)
	default:
		body := text
		if name == "//add" || name == "//kick" || name == "//help" {
			body = strings.TrimPrefix(trimmed, "/")
		}
		if trimmed == "" {
			body = ""
		}
		m.c.publish(message{author: human, text: body, images: m.images})
		m.images = nil
	}
	m.remember(text)
	m.input.Reset()
	return cmd
}

func (m *model) remember(text string) {
	if text != "" && (len(m.sent) == 0 || m.sent[len(m.sent)-1] != text) {
		m.sent = append(m.sent, text)
	}
	m.recall, m.draft = len(m.sent), ""
}

func (m *model) View() tea.View {
	v := tea.NewView("")
	v.MouseMode = tea.MouseModeCellMotion
	v.AltScreen = true
	if m.drag != nil {
		v.Content, _ = m.drag.selection()
		return v
	}
	if m.width < 1 || m.height < 1 {
		return v
	}
	_, top := m.completion()
	if top == "" {
		if m.pending != "" {
			top = faint.Render(m.pending)
		} else {
			top = m.statusLine()
		}
	}
	if len(m.images) > 0 || m.loading != nil {
		var names []string
		for _, img := range m.images {
			names = append(names, img.name)
		}
		if m.loading != nil && m.loading.sendWhenReady {
			names = append(names, "sending when ready…")
		} else if m.loading != nil {
			names = append(names, "loading image…")
		}
		top = strings.Join(names, "  ") + "  " + top
	}
	if m.display.source {
		top = "Source · F2 to return    " + top
	}
	top = ansi.Truncate(top, m.width, "…")
	input := lipgloss.NewStyle().MaxWidth(m.width).Render(m.input.View())
	content := input
	if m.height > 1 {
		content = top + "\n" + input
	}
	if m.history.height > 0 {
		content = m.history.page + "\n" + content
	}
	v.Content = content
	v.Cursor = m.input.Cursor()
	if v.Cursor != nil {
		if m.height > 1 {
			v.Cursor.Position.Y += m.history.height + 1
		}
		if v.Cursor.Position.X >= m.width {
			v.Cursor = nil
		}
	}
	return v
}

// Tab inserts the suffix of the first match. The status line shows the same choices.
func (m *model) completion() (suffix, hint string) {
	line := []rune(strings.Split(m.input.Value(), "\n")[m.input.Line()])
	col := min(m.input.Column(), len(line))
	if col < len(line) && !unicode.IsSpace(line[col]) {
		return "", ""
	}
	start := col
	for start > 0 && !unicode.IsSpace(line[start-1]) {
		start--
	}
	word := string(line[start:col])
	head := strings.TrimSpace(string(line[:start]))
	var options []string
	switch mention := mentionAtCursor.FindStringSubmatch(word); {
	case mention != nil:
		word, options = mention[1], m.c.memberNames()
	case m.input.Line() != 0:
		return "", ""
	case head == "" && strings.HasPrefix(word, "/"):
		options = []string{addUsage, kickUsage, "/help"}
	case head == "/add":
		options = m.c.addable()
	case head == "/kick":
		options = m.c.memberNames()
	default:
		return "", ""
	}

	var matches []string
	for _, label := range options {
		name, _, _ := strings.Cut(label, " ")
		if !strings.HasPrefix(strings.ToLower(name), strings.ToLower(word)) {
			continue
		}
		if len(matches) == 0 {
			suffix = string([]rune(name)[len([]rune(word)):]) + " "
			matches = append(matches, bold.Render(label)+faint.Render(" ⇥"))
		} else {
			matches = append(matches, faint.Render(label))
		}
	}
	if len(matches) == 0 {
		return "", ""
	}
	return suffix, strings.Join(matches, "  ")
}

var faint = lipgloss.NewStyle().Faint(true)

// palette is the members' name colors; the human's is green.
var palette = []string{"6", "5", "3", "4", "1"}

func (c *chat) assignColor(pane string) {
	used := make([]int, len(palette))
	for p, a := range c.agents {
		if color, known := c.colors[p]; known && a.member && p != pane {
			used[color]++
		}
	}
	color, known := c.colors[pane]
	if !known || used[color] > 0 {
		color = slices.Index(used, slices.Min(used))
	}
	c.colors[pane] = color
}

func (c *chat) nameStyle(author, pane string) lipgloss.Style {
	if pane == "" && author == human {
		return bold.Foreground(lipgloss.Color("2"))
	}
	if color, ok := c.colors[pane]; ok {
		return bold.Foreground(lipgloss.Color(palette[color]))
	}
	return bold
}

// statusLine lists members, their state, and any refused deliveries.
func (m *model) statusLine() string {
	c := m.c
	ms := c.members()
	if len(ms) == 0 {
		return faint.Render("no agents in the room yet · /add <kind> starts one")
	}
	parts := make([]string, len(ms))
	for i, a := range ms {
		parts[i] = dot(a) + " " + c.nameStyle(a.Handle(), a.PaneID).Render(a.Handle())
		if state := c.agents[a.PaneID]; state.waiting != "" && len(state.pending) > 0 {
			parts[i] += faint.Render(fmt.Sprintf(" %d queued, %s", len(state.pending), state.waiting))
		}
	}
	return strings.Join(parts, "  ")
}

func dot(a herdr.Agent) string {
	switch a.Status {
	case "idle", "done":
		return "●"
	case "working":
		return "◐"
	case "blocked":
		return "○"
	}
	return "·"
}
