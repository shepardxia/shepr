package chat

import (
	"errors"
	"fmt"
	"net"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/shepardxia/shepr/internal/herdr"
)

func (c *chat) publish(msg message) {
	msg.author = strings.Join(strings.Fields(plainText(msg.author)), " ")
	posted := c.record(msg)
	recipients, visibility := c.recipients(msg)
	posted.audience = visibility
	text := msg.String()
	for _, a := range recipients {
		if a.info.PaneID == msg.pane {
			continue
		}
		if msg.pane == "" || visibility == privateAudience {
			a.localReplies = visibility == privateAudience
		}
		a.pending = append(a.pending, text)
	}
}

func (c *chat) recipients(msg message) ([]*agent, audience) {
	names := mentions(msg.text)
	owner := strings.ToLower(human)
	toHuman := names[owner]
	delete(names, owner)
	var members, addressed []*agent
	for _, a := range c.agents {
		if a.member {
			members = append(members, a)
			if names[strings.ToLower(a.info.Handle())] {
				addressed = append(addressed, a)
			}
		}
	}
	if toHuman || len(addressed) > 0 {
		return addressed, privateAudience
	}
	if sender := c.agents[msg.pane]; sender != nil && sender.localReplies {
		return nil, privateAudience
	}
	return members, roomAudience
}

// attempt identifies the one batch in flight for a pane. Resetting membership
// discards its result but still waits for it before sending the next batch.
type attempt struct {
	pane    string
	batch   []string
	discard bool
}

type deliveredMsg struct {
	attempt *attempt
	err     error
}

func (a *agent) replacePending(text string) {
	a.pending, a.waiting, a.localReplies = nil, "", false
	if text != "" {
		a.pending = []string{text}
	}
	if a.sending != nil {
		a.sending.discard = true
	}
}

// dispatch starts at most one submission per agent. A refused batch waits for
// the next roster poll, not for another timer or an incoming chat message.
func (c *chat) dispatch() []tea.Cmd {
	var cmds []tea.Cmd
	for pane, a := range c.agents {
		if a.sending != nil || a.waiting != "" || len(a.pending) == 0 {
			continue
		}
		if a.info.Status == "blocked" {
			a.waiting = "blocked"
			continue
		}
		d := &attempt{pane: pane, batch: a.pending}
		a.sending, a.pending = d, nil
		text, prompt := strings.Join(d.batch, "\n\n"), c.prompt
		cmds = append(cmds, func() tea.Msg {
			return deliveredMsg{d, prompt(pane, text)}
		})
	}
	return cmds
}

func (c *chat) delivered(msg deliveredMsg) {
	d := msg.attempt
	a := c.agents[d.pane]
	if a == nil || a.sending != d {
		return // the agent disappeared while this request was in flight
	}
	a.sending = nil
	if d.discard || msg.err == nil {
		return
	}
	code := herdr.Code(msg.err)
	var network *net.OpError
	switch {
	case code == "agent_blocked", code == "agent_not_ready", errors.As(msg.err, &network) && network.Op == "dial":
		// No input was written: keep the batch until herdr is reachable and ready.
		a.pending = append(d.batch, a.pending...)
		a.waiting = strings.TrimPrefix(code, "agent_")
		if a.waiting == "" {
			a.waiting = "disconnected"
		}
	case code == "agent_not_found":
		c.note("could not send to " + a.info.Handle() + ": " + msg.err.Error())
	default:
		// A timeout or failed submission may already have written the prompt.
		c.note(fmt.Sprintf("delivery to %s could not be confirmed: %s", a.info.Handle(), msg.err))
	}
}
