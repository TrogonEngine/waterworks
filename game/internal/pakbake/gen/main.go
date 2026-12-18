// Command gen writes game/content/waterworks.pak from assets/. Run it with
// go generate ./game/content after changing a source asset.
package main

import (
	"bytes"
	"context"
	"fmt"
	"os"

	"github.com/trogonengine/waterworks/game/internal/pakbake"
)

func main() {
	var buf bytes.Buffer
	if err := pakbake.Write(context.Background(), "../../assets", &buf); err != nil {
		fmt.Fprintln(os.Stderr, "pakbake:", err)
		os.Exit(1)
	}
	if err := os.WriteFile("waterworks.pak", buf.Bytes(), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "pakbake:", err)
		os.Exit(1)
	}
}
