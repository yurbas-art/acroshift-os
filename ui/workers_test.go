package main

import (
	"runtime"
	"slices"
	"testing"
)

func TestParallelRibbons(t *testing.T) {
	old := runtime.GOMAXPROCS(2)
	defer runtime.GOMAXPROCS(old)
	team := newRenderTeam(2)
	defer team.close()
	a := new(auroraScene)
	for layer := range a.sheets {
		for ch := range a.sheets[layer] {
			for i := range a.sheets[layer][ch] {
				a.sheets[layer][ch][i] = uint32(1 + layer*65536 + ch*512 + i)
			}
		}
	}
	original := slices.Clone(frame[:])
	defer copy(frame[:], original)
	for _, phase := range []float64{0, 1.27, 5.91} {
		r := ribbons{scene: a, t: phase}
		for _, tc := range []renderJob{{r.auroraColumns, 0, 40}, {r.desktopColumns, 0, 43}} {
			clear(frame[:])
			tc.draw(0, tc.end)
			want := slices.Clone(frame[:])
			clear(frame[:])
			team.split(0, tc.end, tc.draw)
			if !slices.Equal(frame[:], want) {
				t.Fatalf("frame mismatch: phase=%v columns=%d", phase, tc.end)
			}
		}
	}
}

func TestParallelRowCopy(t *testing.T) {
	old := mem
	const rows = 7
	const rowBytes = stride * 4
	mem = make([]byte, rowBytes*rows)
	pixels := frame[:rows*stride]
	original := slices.Clone(pixels)
	defer func() { mem = old; copy(pixels, original) }()
	for i := range pixels {
		pixels[i] = uint32(i + 1)
	}
	copyRows(1, rows-1)
	want := slices.Clone(mem)
	for _, n := range []int{1, 2} {
		clear(mem)
		team := newRenderTeam(n)
		team.split(1, rows-1, copyRows)
		team.close()
		if !slices.Equal(mem, want) {
			t.Fatalf("incorrect row range with %d painters", n)
		}
	}
}
