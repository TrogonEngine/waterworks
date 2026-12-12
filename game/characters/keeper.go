package characters

import (
	"crypto/sha256"
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/contracts/assets"
	"github.com/trogonengine/trogon/plugins/anim"
)

type keeperData struct {
	rig  *anim.Rig
	hand int
	hash [32]byte
}

// Decode the model without a renderer so replay and play share a hierarchy.
func keeper() (keeperData, error) {
	var d keeperData
	b, err := files.ReadFile("baked/keeper-4c949a24-9da1-5350-8bc0-ad4fcf84e211.bin")
	if err != nil {
		return d, err
	}
	_, obj, err := assets.Decode(b, assets.DefaultLimits())
	if err != nil {
		return d, err
	}
	m, ok := obj.(*assets.Model)
	if !ok {
		return d, fmt.Errorf("expected keeper model")
	}
	d.rig, err = anim.FromModel(m, 0)
	if err != nil {
		return d, err
	}
	d.hand = slices.IndexFunc(m.Nodes, func(n assets.ModelNode) bool { return n.Name == "hand_r" })
	if d.hand < 0 {
		return d, fmt.Errorf("missing keeper hand_r")
	}
	d.hash = sha256.Sum256(b)
	return d, nil
}

// KeeperRig returns a session-owned rig and the right hand socket.
func KeeperRig() (anim.Rig, int, [32]byte, error) {
	d, err := keeper()
	if err != nil {
		return anim.Rig{}, 0, d.hash, err
	}
	r := *d.rig
	return r, d.hand, d.hash, nil
}
