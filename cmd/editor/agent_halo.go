package main

// What the agents of the live API point at, shown to the human: a halo on
// each entity an agent selected or just changed, a glowing viewport while
// one works, and the button that pauses them. The API itself is only in
// builds with the agentapi tag (agent_selection.go); without it there is
// no feed and nothing here runs.

import (
	"fmt"
	"image"
	"slices"
	"strings"
	"time"
	"unicode"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/core/contracts/world"
)

const (
	agentWorking   = 20 * time.Second        // after a call; agents think between calls
	agentEditShown = 2500 * time.Millisecond // a change glows
	agentPointing  = time.Minute             // a selection outlives the last call
	agentHalos     = 32                      // per agent
	agentParts     = 256                     // meshes outlined together under one group
)

// agentPresence is one agent session in the open document.
type agentPresence struct {
	session           uint32
	name              string
	paused            bool
	active, editedAt  time.Time
	selection, edited []uuid.UUID
	label             string // of the last change
}

// agentFeed is how the agent API answers the editor. version changes
// whenever read may answer differently.
type agentFeed struct {
	version func() uint64
	read    func(world string) []agentPresence
	pause   func(session uint32, paused bool) error
}

// agentMark is one halo before projection.
type agentMark struct {
	entity uuid.UUID
	parts  []uuid.UUID // the meshes outlined: the entity, or those below it
	agent  int
	label  string
	strong bool
}

type agentView struct {
	feed     *agentFeed
	read     bool
	version  uint64
	world    string
	revision uint64
	next     time.Time // when the same answer looks different; zero for never
	present  []agentPresence
	traced   map[uint32]time.Time // the last change logged, by session
	marks    []agentMark
	bar      *ui.AgentBar
	outlines map[uuid.UUID][]vec // mesh support points
}

// pollAgents follows the agents every frame and repaints when what they
// show changed. An agent's edit also moves the 3D proxies, which the
// editor's own commands refresh by themselves.
func (e *editor) pollAgents(now time.Time) {
	a := &e.agents
	if a.feed == nil || e.doc == nil {
		return
	}
	version, name, revision := a.feed.version(), e.doc.World().Name(), e.doc.Revision()
	if revision != e.refreshed && e.drag == nil && e.play == nil && (e.lab == nil || !e.lab.preview) {
		// The world propagates transforms after this system, the edit
		// came before it.
		if st, ok := world.StoreOf(e.doc.World()); ok {
			st.Propagate()
		}
		e.refresh()
	}
	reviewing := e.lab != nil && e.lab.mission && len(e.lab.plan.Alternatives) > 0
	if a.read && a.bar != nil && a.bar.Raised != reviewing {
		a.read = false
	}
	if a.read && version == a.version && name == a.world && revision == a.revision && (a.next.IsZero() || now.Before(a.next)) {
		return
	}
	a.read, a.version, a.world, a.revision, a.next = true, version, name, revision, time.Time{}
	a.present = a.feed.read(name)
	e.traceAgents()
	marks, bar := e.agentMarks(now), e.agentStatus(now)
	same := func(x, y agentMark) bool {
		return x.entity == y.entity && x.agent == y.agent && x.label == y.label && x.strong == y.strong && slices.Equal(x.parts, y.parts)
	}
	if !slices.EqualFunc(marks, a.marks, same) || (bar == nil) != (a.bar == nil) || bar != nil && *bar != *a.bar {
		e.layer = nil
	}
	a.marks, a.bar = marks, bar
}

// within reports whether t is less than d ago, and notes when it ends.
func (a *agentView) within(now, t time.Time, d time.Duration) bool {
	end := t.Add(d)
	if t.IsZero() || !now.Before(end) {
		return false
	}
	if a.next.IsZero() || end.Before(a.next) {
		a.next = end
	}
	return true
}

// status is the bar over the viewport, or nil with no agent at work.
func (e *editor) agentStatus(now time.Time) *ui.AgentBar {
	a := &e.agents
	var working, paused []int
	for i, p := range a.present {
		if p.paused {
			paused = append(paused, i)
		} else if a.within(now, p.active, agentWorking) {
			working = append(working, i)
		}
	}
	who := working
	if len(who) == 0 {
		who = paused
	}
	if len(who) == 0 {
		return nil
	}
	bar := &ui.AgentBar{Name: a.present[who[0]].name, Agent: who[0], Paused: len(working) == 0,
		Raised: e.lab != nil && e.lab.mission && len(e.lab.plan.Alternatives) > 0}
	if len(who) > 1 {
		bar.Name = fmt.Sprintf("%d agents", len(who))
	}
	switch {
	case bar.Paused:
		bar.Detail = "Paused"
	case len(who) > 1:
		bar.Detail = "Working here"
	default:
		bar.Detail = e.agentActivity(a.present[who[0]])
	}
	return bar
}

// agentActivity says in a few words what p does: its last change until it
// selects something else, then that.
func (e *editor) agentActivity(p agentPresence) string {
	if len(p.edited) > 0 && (len(p.selection) == 0 || slices.Contains(p.edited, p.selection[0])) {
		return e.agentChange(p)
	}
	if len(p.selection) > 0 {
		return "Selected " + e.agentNames(p.selection)
	}
	return "Looking around"
}

// change is the label of p's last change, on one short line: the agent
// wrote it.
func (p *agentPresence) change() string {
	s := strings.Join(strings.FieldsFunc(p.label, func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsPrint(r) }), " ")
	if r := []rune(s); len(r) > 40 {
		s = string(r[:39]) + "…"
	}
	if s == "" {
		return "Edit"
	}
	return s
}

// agentNames names ids by their rows: the one, or how many are left.
func (e *editor) agentNames(ids []uuid.UUID) string {
	wanted := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		wanted[id] = true
	}
	n, name := 0, "nothing"
	for i := range e.rows {
		if wanted[e.rows[i].id] {
			n, name = n+1, e.rows[i].name
		}
	}
	if n > 1 {
		return fmt.Sprintf("%d entities", n)
	}
	return name
}

// agentChange is p's last change and what it changed, unless the label
// names that itself.
func (e *editor) agentChange(p agentPresence) string {
	label, name := p.change(), e.agentNames(p.edited)
	if strings.Contains(strings.ToLower(label), strings.ToLower(name)) {
		return label
	}
	return label + " · " + name
}

// traceAgents logs each new change in the agent trace, or in the status
// line while the hierarchy covers it.
func (e *editor) traceAgents() {
	for _, p := range e.agents.present {
		if len(p.edited) == 0 || p.editedAt.Equal(e.agents.traced[p.session]) {
			continue
		}
		if e.agents.traced == nil {
			e.agents.traced = map[uint32]time.Time{}
		}
		e.agents.traced[p.session] = p.editedAt
		line := p.name + ": " + e.agentChange(p)
		if e.lab != nil && e.lab.mission {
			e.lab.logEvent(line)
		} else {
			e.status = line
		}
		e.layer = nil
	}
}

// agentMarks resolves what each agent points at, its fresh changes first.
func (e *editor) agentMarks(now time.Time) []agentMark {
	st, ok := world.StoreOf(e.doc.World())
	if !ok {
		return nil
	}
	var marks []agentMark
	groups := map[uuid.UUID][]uuid.UUID{} // entities without a mesh, and the meshes below
	for i, p := range e.agents.present {
		seen := map[uuid.UUID]bool{}
		add := func(ids []uuid.UUID, strong bool) {
			for _, id := range ids {
				if len(seen) == agentHalos {
					return
				}
				ent, ok := st.Lookup(id)
				if !ok || seen[id] || !st.Has(ent, world.GlobalTransformComponentID) {
					continue
				}
				m := agentMark{entity: id, agent: i, strong: strong}
				if len(seen) == 0 {
					m.label = p.name
					if strong {
						m.label += " · " + p.change()
					}
				}
				seen[id] = true
				if st.Has(ent, gfx.MeshInstanceComponentID) {
					m.parts = []uuid.UUID{id}
				} else {
					groups[id] = nil
				}
				marks = append(marks, m)
			}
		}
		if e.agents.within(now, p.editedAt, agentEditShown) {
			add(p.edited, true)
		}
		if e.agents.within(now, p.active, agentPointing) {
			add(p.selection, false)
		}
	}
	if len(groups) == 0 {
		return marks
	}
	for _, r := range e.rows {
		if !r.mesh {
			continue
		}
		ent, ok := st.Lookup(r.id)
		for depth := 0; ok && depth < 64; depth++ {
			parent, has := st.Get(ent, world.ParentComponentID).(*world.Parent)
			if !has {
				break
			}
			if parts, wanted := groups[parent.Entity]; wanted && len(parts) < agentParts {
				groups[parent.Entity] = append(parts, r.id)
			}
			ent, ok = st.Lookup(parent.Entity)
		}
	}
	for i := range marks {
		if marks[i].parts == nil {
			marks[i].parts = groups[marks[i].entity]
		}
	}
	return marks
}

// agentInput takes the clicks on the agents' bar. Whatever is drawn over
// the viewport keeps its own.
func (e *editor) agentInput(input press) bool {
	ev := input.event
	if e.agents.bar == nil || ev.Device != core.DeviceMouse || ev.Kind != core.InputPress || ev.Code != 0 ||
		e.play != nil || e.viewportGesture() || e.rowDrag != nil || e.browser.drag != nil || e.fields != nil || e.mat != nil ||
		e.menu.group != "" || e.checkout != nil || e.conflict != nil || len(e.reports) > 0 || e.lab != nil && !e.lab.mission {
		return false
	}
	x, y := input.x, input.y
	if e.win != nil {
		w, h := e.win.FramebufferSize()
		if w <= 0 || h <= 0 {
			return false
		}
		x *= float32(e.width) / float32(w)
		y *= float32(e.height) / float32(h)
	}
	p := ui.Editor{Width: e.width, Height: e.height, Dock: e.dock, Agents: e.agents.bar}
	c, pt := p.Controls(), image.Pt(int(x), int(y))
	if pt.In(c.AgentPause) {
		e.pauseAgents(!e.agents.bar.Paused)
	}
	return pt.In(c.AgentBar)
}

// pauseAgents holds or releases every agent in the open document, also
// one that is between two calls.
func (e *editor) pauseAgents(paused bool) {
	verb, n := "Resumed", 0
	if paused {
		verb = "Paused"
	}
	e.layer = nil
	for _, p := range e.agents.present {
		if p.paused == paused {
			continue
		}
		if err := e.agents.feed.pause(p.session, paused); err != nil {
			e.status = err.Error() // it left since
			continue
		}
		n++
		e.status = verb + "    /    " + p.name
	}
	if n > 1 {
		e.status = fmt.Sprintf("%s    /    %d agents", verb, n)
	}
}
