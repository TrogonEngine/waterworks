package main

import (
	"errors"
	"fmt"
	"uuid"

	"github.com/trogonengine/trogon/agents/proposal"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/document"
	"github.com/trogonengine/trogon/editor/inspector"
	"github.com/trogonengine/waterworks/game/rooms"
)

// Only Entity crosses the model boundary. Keep the selected identity, source
// document and revisions local, including when two scenes have identical data.
type proposalTarget struct {
	Entity         proposal.Entity
	Revision       uint64
	doc            *document.Document
	id             uuid.UUID
	entityRevision uint64
	named          bool
}

func (e *editor) proposalTarget() (proposalTarget, error) {
	if e.play != nil {
		return proposalTarget{}, errors.New("stop Play to request an edit")
	}
	if e.pendingPick != nil || e.viewportGesture() {
		return proposalTarget{}, errors.New("finish selecting or moving the entity first")
	}
	if e.conflict != nil || e.checkout != nil || len(e.reports) > 0 {
		return proposalTarget{}, errors.New("finish reviewing scene changes first")
	}
	if e.doc == nil || !e.doc.World().Alive() || e.doc.World().ReadOnly() {
		return proposalTarget{}, errors.New("open an editable scene")
	}
	if e.selected < 0 || e.selected >= len(e.rows) || len(e.extra) != 0 {
		return proposalTarget{}, errors.New("select one entity")
	}
	st, _ := world.StoreOf(e.doc.World())
	id := e.rows[e.selected].id
	obj, ok := st.Lookup(id)
	if !ok {
		return proposalTarget{}, errors.New("selected entity no longer exists")
	}
	if info, ok := st.Get(obj, world.EditorInfoComponentID).(*world.EditorInfo); ok && info.Locked {
		return proposalTarget{}, errors.New("selected entity is locked")
	}
	tr, ok := st.Get(obj, world.TransformComponentID).(*world.Transform)
	if !ok {
		return proposalTarget{}, errors.New("select an entity with a transform")
	}
	t := proposalTarget{
		doc: e.doc, id: id, entityRevision: st.Revision(obj), Revision: e.doc.Revision(),
		Entity: proposal.Entity{Position: tr.Position, Rotation: inspector.Degrees(tr.Rotation), Scale: tr.Scale},
	}
	if n, ok := st.Get(obj, world.NameComponentID).(*world.Name); ok {
		t.named = true
		t.Entity.Name = n.Text.String()
	}
	return t, nil
}

func (e *editor) checkProposalTarget(t proposalTarget) error {
	current, err := e.proposalTarget()
	if err != nil {
		return err
	}
	if current != t {
		return errors.New("scene or selection changed, request a new proposal")
	}
	return nil
}

// Derive both the displayed differences and commands from the captured
// values. A model's description is never evidence of what will be written.
func (e *editor) proposalChanges(t proposalTarget, a proposal.Alternative) ([]core.Command, []string, error) {
	if err := e.checkProposalTarget(t); err != nil {
		return nil, nil, err
	}
	if err := a.Validate(t.Entity); err != nil {
		return nil, nil, err
	}
	before, after := t.Entity, a.ApplyTo(t.Entity)
	var changes []core.Command
	var lines []string
	if before.Name != after.Name {
		if !t.named {
			return nil, nil, errors.New("cannot rename an entity without a name component")
		}
		name, err := core.NewText(after.Name)
		if err != nil {
			return nil, nil, err
		}
		changes = append(changes, core.SetField(t.id, world.NameComponentID, 1, core.TextValue(name)))
		lines = append(lines, fmt.Sprintf("Name   %q → %q", before.Name, after.Name))
	}
	transform := func(id core.FieldID, label string, from, to [3]float32, v core.Value) {
		changes = append(changes, core.SetField(t.id, world.TransformComponentID, id, v))
		lines = append(lines, fmt.Sprintf("%s   %v → %v", label, from, to))
	}
	if before.Position != after.Position {
		transform(1, "Position (m)", before.Position, after.Position, core.Vec3Value(after.Position))
	}
	if before.Rotation != after.Rotation {
		q := inspector.Rotation(after.Rotation)
		transform(2, "Rotation (°)", before.Rotation, after.Rotation, core.QuatValue([4]float32{q.X(), q.Y(), q.Z(), q.W}))
	}
	if before.Scale != after.Scale {
		transform(3, "Scale", before.Scale, after.Scale, core.Vec3Value(after.Scale))
	}
	return changes, lines, nil
}

func (e *editor) reviewProposal(t proposalTarget, a proposal.Alternative) ([]string, error) {
	return e.tryProposal(t, a, nil)
}

func (e *editor) previewProposal(t proposalTarget, a proposal.Alternative) ([]string, error) {
	e.clearProposalPreview()
	return e.tryProposal(t, a, func(tmp *core.World, _ []core.Command) error {
		dst, _ := world.StoreOf(tmp)
		dst.Propagate()
		e.showProposalTransforms(dst)
		return nil
	})
}

// proposedLevel is for testing before approval. Build a detached bundle of
// the same unsaved inputs as Play, changing only the candidate document.
// Leave any currently displayed viewport alternative alone.
func (e *editor) proposedLevel(t proposalTarget, a proposal.Alternative) (*rooms.Bundle, error) {
	var data []byte
	_, err := e.tryProposal(t, a, func(tmp *core.World, cmds []core.Command) error {
		var err error
		data, err = t.doc.SnapshotPreview(tmp, cmds)
		return err
	})
	if err != nil {
		return nil, err
	}
	return e.levelSourcesWith(t.doc, data)
}

// Like document edits, call between systems. Rebuild each alternative from
// the unsaved edit world, so switching proposals never compounds transforms.
func (e *editor) tryProposal(t proposalTarget, a proposal.Alternative, inspect func(*core.World, []core.Command) error) (lines []string, err error) {
	cmds, lines, err := e.proposalChanges(t, a)
	if err != nil {
		return nil, err
	}
	app := e.doc.World().App()
	tmp, err := app.CreateWorld(core.WorldConfig{Name: "editor:proposal", Mode: core.WorldEdit})
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, app.DestroyWorld(tmp)) }()
	src, _ := world.StoreOf(e.doc.World())
	dst, _ := world.StoreOf(tmp)
	if _, err = world.Clone(dst, src, core.ScenePersist, nil); err != nil {
		return nil, err
	}
	if _, err = tmp.Commands().Apply(&core.Batch{Author: core.Author{Kind: core.AuthorAgent}, Commands: cmds}); err != nil {
		return nil, err
	}
	if inspect != nil {
		if err = inspect(tmp, cmds); err != nil {
			return nil, err
		}
	}
	return lines, nil
}

// Reproject descendants too. Parent movement can change many proxy poses
// even though the command batch writes only to the selected entity.
func (e *editor) showProposalTransforms(st world.Store) {
	if e.view == nil {
		return
	}
	v, _ := world.StoreOf(e.view)
	for i, r := range e.rows {
		if r.hidden || (!r.mesh && !r.light) {
			continue
		}
		obj, ok := st.Lookup(r.id)
		if !ok {
			continue
		}
		g := st.Get(obj, world.GlobalTransformComponentID).(*world.GlobalTransform)
		tr := v.Get(r.proxy, world.TransformComponentID).(*world.Transform)
		if r.mesh {
			previewTransform(v, r, *g)
			if r.bottle && !e.marked(i) {
				tr.Scale = vec{.068 * g.Scale[0], .115 * g.Scale[1], .068 * g.Scale[2]}
			}
		} else {
			tr.Position, tr.Rotation = g.Position, g.Rotation
		}
	}
	v.Touch()
	v.Propagate()
	e.layer = nil
}

func (e *editor) clearProposalPreview() {
	if e.play == nil && e.view != nil && e.view.Alive() && e.doc != nil && e.doc.World().Alive() {
		e.refresh()
	}
}

// applyProposal is the only path that writes to the document. The editor
// must have received explicit approval for this alternative.
func (e *editor) applyProposal(t proposalTarget, a proposal.Alternative) error {
	defer e.clearProposalPreview()
	commands, _, err := e.proposalChanges(t, a)
	if err != nil {
		return err
	}
	result, err := e.doc.ApplyBatch(document.Batch{
		AgentID: "editor.proposal", IdempotencyKey: uuid.NewV4().String(),
		Label: "Agent proposal", Commands: commands, Approved: true, // the human's Ctrl+Z undoes it
		Preconditions: []core.Precondition{{Entity: t.id, Revision: t.entityRevision}},
	})
	if err != nil && result.Revision != 0 {
		return fmt.Errorf("applied in memory, journal failed: %w", err)
	}
	return err
}
