package main

import "testing"

func TestCopyRowsIncludesPadding(t *testing.T) {
	saved := mem
	const rowBytes = stride * 4
	mem = make([]byte, 3*rowBytes)
	last := 2*stride - 1
	pixel := frame[last]
	defer func() { mem = saved; frame[last] = pixel }()
	mem[rowBytes-1], mem[2*rowBytes] = 1, 2
	frame[last] = 0xffffffff
	copyRows(1, 2)
	if mem[rowBytes-1] != 1 || mem[2*rowBytes] != 2 {
		t.Fatal("overwrote adjacent row")
	}
	if mem[2*rowBytes-1] != 255 {
		t.Fatal("row was truncated")
	}
}
