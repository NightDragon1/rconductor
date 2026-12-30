// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package feed brings the messages a game server sends unasked (WebRCON,
// BattlEye) to the topic server.<id>.feed (PROT-004, D-390): masked like
// container logs, bounded in size, number and rate, never stored. The rights
// at the topic are those of the logs; the hub checks them.
package feed

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/NightDragon1/rconductor/internal/agentproto"
	"github.com/NightDragon1/rconductor/internal/foreign"
)

// Limits of the messages per server.
const (
	MaxMessage = 4 << 10
	MaxQueue   = 64
	// One event per Interval with at most batch messages: at most 50
	// messages per second.
	Interval = 250 * time.Millisecond
	batch    = 12
)

// Masking masks lines of a server (UI-022).
type Masking interface {
	ServerLines(ctx context.Context, serverID string, lines []string) []string
}

// Bus publishes data to the subscribers of a topic of a server; the event
// hub implements it.
type Bus interface {
	PublishAgentData(serverID, kind string, data any)
}

// Line is one message; the text is foreign data (SEC-006).
type Line struct {
	Text string `json:"text"`
}

// Messages is the data of server.<id>.feed. First numbers the first line
// within Run, as with the container logs; Omitted counts the messages left
// out right before it. Lines is empty when messages were left out and none
// followed.
type Messages struct {
	Lines   []Line `json:"lines"`
	First   uint64 `json:"first"`
	Run     string `json:"run"`
	Omitted uint64 `json:"omitted"`
}

// Feed queues the messages of all servers.
type Feed struct {
	ctx  context.Context //nolint:containedctx // the life of the workers
	mask Masking
	bus  Bus
	run  string

	mu      sync.Mutex
	servers map[string]*queue
}

type item struct {
	n    uint64
	text string
}

// queue holds the messages of one server that wait; next numbers every
// message, sent is the number after the last one told to the browsers.
type queue struct {
	items      []item
	next, sent uint64
	working    bool
}

// New returns a feed whose workers end with ctx.
func New(ctx context.Context, mask Masking, bus Bus) *Feed {
	return &Feed{ctx: ctx, mask: mask, bus: bus, run: strconv.FormatInt(time.Now().UnixNano(), 36), servers: map[string]*queue{}}
}

// Message takes a message of a game server and never blocks, so that no
// command waits for messages; over MaxQueue it is counted and left out.
func (f *Feed) Message(serverID, text string) {
	// The masking sees more than what is sent, so that the cut does not
	// hide the end of a secret from it.
	text, _ = foreign.LogText(text, agentproto.MaxLogLine)
	if foreign.Blank(text) || f.ctx.Err() != nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	q := f.servers[serverID]
	if q == nil {
		q = &queue{next: 1, sent: 1}
		f.servers[serverID] = q
	}
	if len(q.items) < MaxQueue {
		q.items = append(q.items, item{n: q.next, text: text})
	}
	q.next++
	if !q.working {
		q.working = true
		go f.work(serverID, q)
	}
}

// work sends what waits, one event per Interval, and ends when nothing does.
func (f *Feed) work(serverID string, q *queue) {
	for {
		m, ok := f.take(q)
		if !ok {
			return
		}
		if len(m.Lines) > 0 {
			texts := make([]string, len(m.Lines))
			for i, l := range m.Lines {
				texts[i] = l.Text
			}
			for i, text := range f.mask.ServerLines(f.ctx, serverID, texts) {
				m.Lines[i].Text, _ = foreign.Text(text, MaxMessage)
			}
		}
		f.bus.PublishAgentData(serverID, "feed", m)
		select {
		case <-f.ctx.Done():
			return
		case <-time.After(Interval):
		}
	}
}

// take removes the next event of a queue: messages without a gap between
// them, at most batch.
func (f *Feed) take(q *queue) (Messages, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := Messages{Lines: []Line{}, First: q.next, Run: f.run}
	n := 0
	for n < len(q.items) && n < batch && q.items[n].n == q.items[0].n+uint64(n) {
		m.Lines = append(m.Lines, Line{Text: q.items[n].text})
		n++
	}
	if n > 0 {
		m.First = q.items[0].n
	}
	m.Omitted = m.First - q.sent
	if n == 0 && m.Omitted == 0 {
		q.working = false
		return Messages{}, false
	}
	q.sent = m.First + uint64(n)
	q.items = append([]item(nil), q.items[n:]...)
	return m, true
}
