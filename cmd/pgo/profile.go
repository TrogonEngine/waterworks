package main

import (
	"bufio"
	"bytes"
	"cmp"
	"compress/gzip"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
)

const (
	listHeader = "GO PREPROFILE V1"
	weights    = 1_000_000 // the weights of a profile add up to this
	keep       = .995      // of the weight; the compiler ignores the tail
	firstLine  = 1000      // of every function: offsets are what counts
)

// edge is one call site: the compiler inlines and devirtualizes by these.
type edge struct {
	caller, callee string
	offset         int // lines from the start of the caller
	weight         int64
}

// parse reads the output of go tool preprofile.
func parse(r io.Reader) ([]edge, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 1<<20)
	if !sc.Scan() || sc.Text() != listHeader {
		return nil, fmt.Errorf("unexpected profile list %q", sc.Text())
	}
	var edges []edge
	for sc.Scan() {
		e := edge{caller: sc.Text()}
		if !sc.Scan() {
			break
		}
		e.callee = sc.Text()
		if !sc.Scan() {
			break
		}
		if _, err := fmt.Sscan(sc.Text(), &e.offset, &e.weight); err != nil {
			return nil, fmt.Errorf("profile list: %w", err)
		}
		edges = append(edges, e)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(edges) == 0 {
		return nil, fmt.Errorf("the profile has no calls")
	}
	return edges, nil
}

type site struct {
	caller, callee string
	offset         int
}

func shares(edges []edge) map[site]float64 {
	var total float64
	for _, e := range edges {
		total += float64(e.weight)
	}
	m := make(map[site]float64, len(edges))
	for _, e := range edges {
		m[site{e.caller, e.callee, e.offset}] += float64(e.weight) / total
	}
	return m
}

// join adds profiles up with equal shares, and keeps the hot calls with
// their weights rounded to two digits: sampling noise is larger than that.
func join(profiles ...[]edge) []edge {
	sum := map[site]float64{}
	for _, p := range profiles {
		for s, w := range shares(slices.DeleteFunc(p, foreign)) {
			sum[s] += w / float64(len(profiles))
		}
	}
	var all []edge
	for s, w := range sum {
		all = append(all, edge{s.caller, s.callee, s.offset, int64(w*weights + .5)})
	}
	slices.SortFunc(all, order)
	var kept int64
	for i := range all {
		if all[i].weight == 0 || float64(kept) >= keep*weights {
			all = all[:i]
			break
		}
		kept += all[i].weight
		all[i].weight = round(all[i].weight)
	}
	slices.SortFunc(all, order)
	return all
}

// foreign drops calls of the command that was profiled. Its main package is
// not the game's.
func foreign(e edge) bool {
	return strings.HasPrefix(e.caller, "main.") || strings.HasPrefix(e.callee, "main.") || e.offset < -firstLine
}

func order(a, b edge) int {
	return cmp.Or(cmp.Compare(b.weight, a.weight), cmp.Compare(a.caller, b.caller), cmp.Compare(a.callee, b.callee), cmp.Compare(a.offset, b.offset))
}

func round(w int64) int64 {
	unit := int64(1)
	for w/unit >= 100 {
		unit *= 10
	}
	return (w + unit/2) / unit * unit
}

// compare prints the calls whose weight changed most and returns the share
// of the weight two profiles have in common.
func compare(old, next []edge, out io.Writer) float64 {
	was, is := shares(old), shares(next)
	type change struct {
		site
		was, is float64
	}
	var changes []change
	var common float64
	for s, w := range is {
		common += min(w, was[s])
		changes = append(changes, change{s, was[s], w})
	}
	for s, w := range was {
		if _, ok := is[s]; !ok {
			changes = append(changes, change{s, w, 0})
		}
	}
	slices.SortFunc(changes, func(a, b change) int {
		return cmp.Or(cmp.Compare(math.Abs(b.is-b.was), math.Abs(a.is-a.was)), cmp.Compare(a.caller, b.caller), cmp.Compare(a.callee, b.callee), cmp.Compare(a.offset, b.offset))
	})
	for _, c := range changes[:min(len(changes), 10)] {
		fmt.Fprintf(out, "%5.2f%% -> %5.2f%%  %s -> %s\n", 100*c.was, 100*c.is, c.caller, c.callee)
	}
	return common
}

// encode writes the calls as a pprof CPU profile with one sample of two
// frames for each. The same calls give the same bytes.
func encode(edges []edge) []byte {
	var p message
	names := map[string]uint64{"": 0}
	table := []string{""}
	str := func(s string) uint64 {
		id, ok := names[s]
		if !ok {
			id = uint64(len(table))
			names[s] = id
			table = append(table, s)
		}
		return id
	}
	var kind message
	kind.number(1, str("samples"))
	kind.number(2, str("count"))
	p.bytes(1, kind)
	type place struct {
		function string
		line     int
	}
	locations, functions := map[place]uint64{}, map[string]uint64{}
	var tables message
	locate := func(function string, offset int) uint64 {
		at := place{function, firstLine + offset}
		if id, ok := locations[at]; ok {
			return id
		}
		f, ok := functions[function]
		if !ok {
			f = uint64(len(functions) + 1)
			functions[function] = f
			var m message
			m.number(1, f)
			m.number(2, str(function))
			m.number(3, str(function))
			m.number(5, firstLine)
			tables.bytes(5, m)
		}
		id := uint64(len(locations) + 1)
		locations[at] = id
		var line, m message
		line.number(1, f)
		line.number(2, uint64(at.line))
		m.number(1, id)
		m.bytes(4, line)
		tables.bytes(4, m)
		return id
	}
	for _, e := range edges {
		var m, stack, value message
		stack = binary.AppendUvarint(stack, locate(e.callee, 0)) // the leaf first
		stack = binary.AppendUvarint(stack, locate(e.caller, e.offset))
		value = binary.AppendUvarint(value, uint64(e.weight))
		m.bytes(1, stack)
		m.bytes(2, value)
		p.bytes(2, m)
	}
	p = append(p, tables...)
	for _, s := range table {
		p.bytes(6, message(s))
	}
	var out bytes.Buffer
	w, _ := gzip.NewWriterLevel(&out, gzip.BestCompression)
	_, _ = w.Write(p) // a bytes.Buffer takes everything
	_ = w.Close()
	return out.Bytes()
}

// message builds one protocol buffer message.
type message []byte

func (m *message) number(field int, v uint64) {
	*m = binary.AppendUvarint(binary.AppendUvarint(*m, uint64(field)<<3), v)
}

func (m *message) bytes(field int, b message) {
	*m = binary.AppendUvarint(binary.AppendUvarint(*m, uint64(field)<<3|2), uint64(len(b)))
	*m = append(*m, b...)
}
