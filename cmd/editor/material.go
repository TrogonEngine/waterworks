package main

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/ui"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/browser"
	"github.com/trogonengine/trogon/editor/document"
	"github.com/trogonengine/trogon/editor/material"
)

type materialEdit struct {
	sphere   *sphereRequest
	reload   *sphereRequest
	pending  bool
	doc      *material.Document
	id       assets.GUID
	textures []string
	index    int
	typing   bool
	hex      string
	slider   int
	preview  [4]float32
}

// Keep saved material colours outside the scene history. The greybox
// preview approximates emission by adding it to the linear vertex tint.
func (e *editor) rememberMaterial(id assets.GUID, d *material.Document) {
	if e.materials == nil {
		e.materials = map[uuid.UUID][4]float32{}
	}
	values := d.Values()
	c := values.BaseColor
	for i, v := range values.Emissive {
		c[i] += v
	}
	e.materials[id.UUID()] = c
}

func (e *editor) loadMaterials() {
	st, _ := world.StoreOf(e.doc.World())
	seen := map[assets.GUID]bool{}
	for _, r := range e.rows {
		if !r.mesh || r.bottle {
			continue
		}
		ent, _ := st.Lookup(r.id)
		id := assets.GUID(st.Get(ent, gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Material)
		if seen[id] || id.IsZero() {
			continue
		}
		seen[id] = true
	}
	docs, err := material.OpenSet(e.root, seen)
	if err != nil {
		return
	}
	for id, d := range docs {
		e.rememberMaterial(id, d)
	}
}

func (e *editor) openMaterial() error {
	st, _ := world.StoreOf(e.doc.World())
	ent, _ := st.Lookup(e.rows[e.selected].id)
	mesh, ok := st.Get(ent, gfx.MeshInstanceComponentID).(*gfx.MeshInstance)
	if !ok {
		return fmt.Errorf("selection has no material")
	}
	return e.editMaterial(assets.GUID(mesh.Material))
}

func (e *editor) editMaterial(id assets.GUID) error {
	return e.editMaterialWith(id, document.Recovery{Replay: e.recovery.Replay, Safe: e.recovery.Safe})
}

func (e *editor) editMaterialWith(id assets.GUID, recovery document.Recovery) error {
	d, err := material.Open(e.root, id)
	if err != nil {
		return err
	}
	paths, err := d.Textures()
	if err != nil {
		return err
	}
	// Cache only the saved colour. A recovered preview must disappear on discard.
	e.rememberMaterial(id, d)
	err = d.BeginEditing(e.doc.World().App(), recovery, e.journals)
	pending := errors.Is(err, document.ErrRecovery) && !recovery.Replay && !recovery.Safe
	if err != nil && !pending {
		return err
	}
	e.mat = &materialEdit{doc: d, id: id, textures: paths, slider: -1, pending: pending}
	e.dock.SelectionTab = false
	e.mat.show(e, nil)
	if !pending {
		session := d.Session()
		if session.PendingMerge() {
			e.status = "Material changed on disk. Recovered edits kept separate."
		}
		if session.RecoveryNotice().Record != 0 {
			e.showRecovery(d.Path(), session)
		}
	}
	return nil
}
func (m *materialEdit) base() [4]float32 {
	if m.slider >= 0 {
		return m.preview
	}
	return m.doc.Values().BaseColor
}
func (m *materialEdit) packet() *ui.MaterialPanel {
	values := m.doc.Values()
	c := m.base()
	p := &ui.MaterialPanel{Name: filepath.Base(m.doc.Path()), Emission: values.Emissive, Dirty: m.doc.Dirty(), Typing: m.typing}
	if m.sphere != nil {
		p.Preview = m.sphere.image
		p.PreviewFailed = m.sphere.failed || (m.reload != nil && m.reload.failed)
	}
	for i := range p.RGB {
		p.RGB[i] = material.SRGB(c[i])
	}
	p.Hex = fmt.Sprintf("%02X%02X%02X", p.RGB[0], p.RGB[1], p.RGB[2])
	if m.typing {
		p.Hex = m.hex + "|"
	}
	if len(m.textures) > 0 {
		p.Texture = filepath.Base(m.textures[m.index])
	}
	return p
}
func (m *materialEdit) show(e *editor, err error) {
	e.layer = nil
	if m.pending {
		e.status = "Unsaved material edits    /    Enter to recover    /    Esc to leave for later"
		if err != nil {
			e.status = err.Error()
		}
		return
	}
	e.status = "Editing " + m.doc.Path()
	if err != nil {
		e.status = err.Error()
	}
	st, _ := world.StoreOf(e.doc.World())
	view, _ := world.StoreOf(e.view)
	base := m.base()
	values := m.doc.Values()
	values.BaseColor = base
	m.queueSphere(values)
	if m.reload != nil && !m.reload.ready && err == nil {
		e.status = "Reloading material    /    Esc to cancel"
	}
	if m.slider >= 0 {
		// Start the drag sample before the next update processes more motion.
		e.pollSphere()
	}
	emission := values.Emissive
	for i, x := range emission {
		base[i] += x
	}
	for _, r := range e.rows {
		if !r.mesh || r.hidden {
			continue
		}
		obj, _ := st.Lookup(r.id)
		if st.Get(obj, gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Material == m.id.UUID() {
			view.Get(r.proxy, gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Color = base
		}
	}
	view.Touch()
}

func (e *editor) materialPointer(kind core.InputKind, x, y int) {
	m := e.mat
	if m.pending {
		return
	}
	x -= e.width - ui.MaterialWidth
	if kind == core.InputPress {
		m.typing = false
		e.layer = nil
		if x < 16 || x > ui.MaterialWidth-16 {
			return
		}
		if y >= ui.MaterialHex && y < ui.MaterialHex+36 {
			m.hex = ""
			m.typing = true
			return
		}
		if y < ui.MaterialSlider || y >= ui.MaterialSlider+3*ui.MaterialStride {
			return
		}
		m.slider = (y - ui.MaterialSlider) / ui.MaterialStride
		m.preview = m.doc.Values().BaseColor
	}
	if m.slider < 0 {
		return
	}
	v := byte(math.Round(255 * float64(max(0, min(ui.MaterialWidth-96, x-48))) / float64(ui.MaterialWidth-96)))
	m.preview[m.slider] = material.Linear(v)
	var err error
	if kind == core.InputRelease {
		err = m.doc.SetBase(m.preview)
		m.slider = -1
	}
	m.show(e, err)
}

func (e *editor) materialKey(k chord) {
	m := e.mat
	if m.pending {
		switch k.key {
		case platform.KeyEscape:
			e.closeMaterial()
		case platform.KeyEnter:
			if err := e.editMaterialWith(m.id, document.Recovery{Replay: true}); err != nil {
				m.show(e, err)
			}
		}
		return
	}
	var err error
	switch {
	case k.key == platform.KeyEscape:
		if m.slider >= 0 || m.typing {
			m.slider = -1
			m.typing = false
			break
		}
		if m.reload != nil && !m.reload.ready {
			m.cancelReload()
			e.status = "Reload cancelled    /    Ctrl+R to retry"
			e.layer = nil
			return
		}
		if m.doc.Dirty() {
			e.status = "Ctrl+S saves the material. Ctrl+Backspace discards its unsaved changes."
			e.layer = nil
			return
		}
		e.closeMaterial()
		return
	case m.slider >= 0:
		return
	case k.ctrl && k.key == platform.KeyBackspace:
		e.closeMaterial()
		return
	case m.typing:
		switch {
		case k.key == platform.KeyEnter:
			rgb, ok := material.ParseHex(m.hex)
			if !ok {
				err = fmt.Errorf("enter six hex digits")
				break
			}
			c := m.base()
			copy(c[:], rgb[:])
			err = m.doc.SetBase(c)
			m.typing = false
		case k.key == platform.KeyBackspace || k.ctrl && k.key == platform.KeyZ:
			if len(m.hex) > 0 {
				m.hex = m.hex[:len(m.hex)-1]
			}
		case !k.ctrl && len(m.hex) < 6:
			if k.key >= platform.KeyA && k.key <= platform.KeyF {
				m.hex += string(rune('A' + k.key - platform.KeyA))
			} else if ch := numberChar(k); len(ch) == 1 && ch[0] >= '0' && ch[0] <= '9' {
				m.hex += ch
			}
		}
	case k.ctrl && k.key == platform.KeyR:
		m.cancelReload()
		m.reload = &sphereRequest{values: m.doc.Values(), cache: new(browser.MaterialSphere)}
	case k.ctrl && k.key == platform.KeyS:
		err = m.doc.Save()
		if err == nil {
			e.rememberMaterial(m.id, m.doc)
		}
	case k.ctrl && k.key == platform.KeyZ:
		err = m.doc.Undo()
	case k.ctrl && k.key == platform.KeyY:
		err = m.doc.Redo()
	case k.key == platform.KeyUp || k.key == platform.KeyDown:
		v := m.doc.Values().Emissive
		step := float32(.25)
		if k.key == platform.KeyDown {
			step = -step
		}
		for i := range v {
			v[i] = max(0, v[i]+step)
		}
		err = m.doc.SetEmission(v)
	case len(m.textures) > 0:
		switch k.key {
		case platform.KeyLeft:
			m.index = (m.index + len(m.textures) - 1) % len(m.textures)
		case platform.KeyRight:
			m.index = (m.index + 1) % len(m.textures)
		case platform.KeyEnter:
			err = m.doc.SetTexture(assets.SlotBaseColor, m.textures[m.index])
		}
	}
	m.show(e, err)
}
func (e *editor) closeMaterial() {
	if err := e.mat.doc.Close(true); err != nil {
		e.mat.show(e, err)
		return
	}
	e.mat.cancelReload()
	e.mat.sphere.stop()
	e.mat = nil
	e.loadMaterials()
	e.status = "Returned to scene"
	e.refresh()
}
