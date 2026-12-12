// Command characterbake prepares the two Waterworks models for embedding.
// Run after generating the source GLBs in tools/characters.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/trogonengine/trogon/contracts/assets"
	"github.com/trogonengine/trogon/plugins/assets/bake"
)

// Bake beside the runtime loader so release binaries need no glTF importer.
func bakeCharacter(root, dest, name string, data []byte) error {
	meta, err := os.ReadFile(filepath.Join(root, name, name+".glb.meta"))
	if err != nil {
		return err
	}
	m, err := bake.ParseMeta(meta)
	if err != nil {
		return err
	}
	in := bake.NewImportContext("characters/"+name+"/"+name+".glb", m.GUID, data, m.Settings, assets.Limits{}, nil)
	if err = (bake.GLTFImporter{}).Import(context.Background(), in); err != nil {
		return err
	}
	if len(in.Warnings()) > 0 {
		return fmt.Errorf("baking %s: %v", name, in.Warnings())
	}
	if err = os.MkdirAll(dest, 0755); err != nil {
		return err
	}
	for _, out := range in.Outputs() {
		if err = os.WriteFile(filepath.Join(dest, name+"-"+out.GUID.String()+".bin"), out.Data, 0644); err != nil {
			return err
		}
	}
	return nil
}

func main() {
	const root = "../../../assets/characters"
	for _, name := range []string{"keeper", "tender"} {
		data, err := os.ReadFile(filepath.Join(root, name, name+".glb"))
		if err != nil {
			panic(err)
		}
		if err = bakeCharacter(root, "../../characters/baked", name, data); err != nil {
			panic(err)
		}
	}
}
