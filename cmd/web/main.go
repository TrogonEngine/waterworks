// Command web builds the browser demo of The Waterworks, rooms 1 to 3,
// and serves it (§15.17, §16.7).
//
//	go run ./cmd/web [-addr 127.0.0.1:8080] [-out DIR] [-tags dev]
//
// Open the printed address in a browser with WebGPU. With -out the site
// stays in DIR and nothing is served.
//
// Another server can host DIR if it answers range requests for the pak,
// serves the .gz beside each file as its gzip encoding and uses https:
// browsers offer WebGPU and origin-private storage to secure pages only.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"time"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:])
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "web:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("web", flag.ContinueOnError)
	addr := fs.String("addr", "127.0.0.1:8080", "address to serve")
	out := fs.String("out", "", "write the site to this directory and exit")
	tags := fs.String("tags", "", "build tags for the game, e.g. dev")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected arguments %q", fs.Args())
	}
	dir := *out
	if dir == "" {
		tmp, err := os.MkdirTemp("", "waterworks-web-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		dir = tmp
	}
	s, err := build(ctx, ".", dir, *tags)
	if err != nil {
		return err
	}
	fmt.Printf("wasm %d bytes, %d compressed; pak %d bytes\n", s.Wasm.Size, s.compressed, s.Pak.Size)
	if *out != "" {
		return nil
	}
	l, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	fmt.Printf("http://%s/\n", l.Addr())
	srv := &http.Server{Handler: handler(dir), ReadHeaderTimeout: 10 * time.Second}
	stop := context.AfterFunc(ctx, func() { srv.Close() })
	defer stop()
	if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
