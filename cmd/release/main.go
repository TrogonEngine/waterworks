// Command release builds the Linux release archive of The Waterworks.
//
//	go run ./cmd/release [-out DIR] [-allow-modified]
//
// The archive holds one directory with the game, a desktop entry and an
// icon. The game reads neither: its assets are inside the binary. To put
// the game in the desktop's menu, copy the binary to a directory on PATH
// (~/.local/bin), the entry to ~/.local/share/applications and the icon to
// ~/.local/share/icons/hicolor/scalable/apps.
//
// A commit and a toolchain give one archive, byte for byte, wherever the
// checkout is. The archive is not signed.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:])
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("release", flag.ContinueOnError)
	out := fs.String("out", ".", "directory for the archive")
	modified := fs.Bool("allow-modified", false, "build a checkout with uncommitted changes, for a trial")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected arguments %q", fs.Args())
	}
	a, err := build(ctx, ".", *out, *modified)
	if err != nil {
		return err
	}
	fmt.Printf("%x  %s\n", a.sum, a.path)
	return nil
}
