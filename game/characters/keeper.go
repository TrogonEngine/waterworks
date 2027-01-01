package characters

import (
	"crypto/sha256"
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/animation"
	"github.com/trogonengine/trogon/core/contracts/assets"
)

// Keeper is the Keeper's hierarchy and clips, with the joints that the
// simulation drives.
type Keeper struct {
	Rig         *anim.Rig
	Hips        int
	Elbow, Hand int       // of the right arm, which carries
	Legs        [2][3]int // thigh, knee and ankle, left and right
	Hash        [32]byte
}

// LoadKeeper decodes the model without a renderer so replay and play share a
// hierarchy. The caller owns the rig.
func LoadKeeper() (*Keeper, error) {
	_, m, b, err := model("keeper")
	if err != nil {
		return nil, err
	}
	k := &Keeper{Hash: sha256.Sum256(b)}
	if k.Rig, err = anim.FromModel(m, 0); err != nil {
		return nil, err
	}
	for name, joint := range map[string]*int{
		"hips": &k.Hips, "elbow_r": &k.Elbow, "hand_r": &k.Hand,
		"thigh_l": &k.Legs[0][0], "knee_l": &k.Legs[0][1], "ankle_l": &k.Legs[0][2],
		"thigh_r": &k.Legs[1][0], "knee_r": &k.Legs[1][1], "ankle_r": &k.Legs[1][2],
	} {
		if *joint = slices.IndexFunc(m.Nodes, func(n assets.ModelNode) bool { return n.Name == name }); *joint < 0 {
			return nil, fmt.Errorf("missing keeper %s", name)
		}
	}
	return k, nil
}

// TenderRig decodes the tender's hierarchy and clips without a renderer.
func TenderRig() (*anim.Rig, error) {
	_, m, _, err := model("tender")
	if err != nil {
		return nil, err
	}
	return anim.FromModel(m, 0)
}
