package main

import (
	"encoding/binary"
	"fmt"
	vt "github.com/hinshun/vt10x"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
	"unsafe"
)

// Cache one page of the atlas per colour pair and alphabet. Only the UI
// goroutine touches the cache. The renderer never receives terminal strings.
type pageKey struct{ first, fg, bg int }
type page [64][512]uint32
type renderer struct {
	child   *exec.Cmd
	in      io.WriteCloser
	out     io.ReadCloser
	pages   map[pageKey]*page
	batches int
}

var gpu *renderer

func (g *renderer) close() {
	g.in.Close()
	g.out.Close()
	g.child.Process.Kill()
	g.child.Wait()
}

func startGPU() error {
	path, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(filepath.Join(filepath.Dir(path), "gpu-glyphs"))
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	g := &renderer{cmd, in, out, make(map[pageKey]*page), 0}
	timer := time.AfterFunc(2*time.Second, func() { cmd.Process.Kill() })
	defer timer.Stop()
	if _, err = in.Write(font); err != nil {
		g.close()
		return err
	}
	gpu = g
	return nil
}

func (g *renderer) fetch(k pageKey) (*page, error) {
	timer := time.AfterFunc(2*time.Second, func() { g.child.Process.Kill() })
	defer timer.Stop()
	count := min(64, len(font)/512-k.first)
	req := make([]byte, 4+12*count)
	put := binary.LittleEndian.PutUint32
	put(req, uint32(count))
	for i := 0; i < count; i++ {
		put(req[4+i*12:], uint32(k.first+i))
		put(req[8+i*12:], uint32(k.fg))
		put(req[12+i*12:], uint32(k.bg))
	}
	if _, err := g.in.Write(req); err != nil {
		return nil, err
	}
	var raw [256 * 128]uint32
	if _, err := io.ReadFull(g.out, unsafe.Slice((*byte)(unsafe.Pointer(&raw[0])), len(raw)*4)); err != nil {
		return nil, err
	}
	p := new(page)
	for i := 0; i < count; i++ {
		for y := 0; y < 32; y++ {
			src := (i/16*32+y)*256 + i%16*16
			copy(p[i][16*y:16*y+16], raw[src:src+16])
		}
	}
	if len(g.pages) >= 48 {
		clear(g.pages)
	}
	g.pages[k] = p
	g.batches++
	return p, nil
}

func (g *renderer) blit(n, x, y, z, fg int) bool {
	k := pageKey{n / 64 * 64, fg, under}
	p := g.pages[k]
	if p == nil {
		var err error
		p, err = g.fetch(k)
		if err != nil {
			fmt.Println("GPU fallback:", err)
			g.close()
			gpu = nil
			return false
		}
		if g.batches == 1 {
			fmt.Println("GPU glyphs: Adreno 220")
		}
	}
	a := &p[n%64]
	dest, stride := pixels[:], 1280
	if scene != nil {
		dest, stride = frame[:], 736
	}
	if terminalDrawing {
		dest, stride = terminalFrame[:], 1408
	}
	if z == 1 {
		for j := 0; j < 32; j++ {
			offset := (y+j)*stride + x
			copy(dest[offset:offset+16], a[16*j:16*j+16])
		}
	} else {
		for j, c := range a {
			i := (y+j/16*2)*stride + x + j%16*2
			dest[i], dest[i+1], dest[i+stride], dest[i+stride+1] = c, c, c, c
		}
	}
	return true
}

func benchGPU() {
	term = vt.New(vt.WithSize(43, 20), vt.WithWriter(io.Discard))
	for i := 0; i < 19; i++ {
		fmt.Fprintf(term, "\033[3%dm%02d AcroShift / Привет / 0123456789 ABC\033[0m\r\n", i%8, i)
	}
	const loops = 12
	measure := func() time.Duration {
		t := time.Now()
		for i := 0; i < loops; i++ {
			compose()
		}
		return time.Since(t) / loops
	}
	for _, a := range []int{0, 90, 180, 270} {
		rotation = a
		landscape = a == 90 || a == 270
		if landscape {
			columns, rows = 78, 10
		} else {
			columns, rows = 43, 20
		}
		term.Resize(columns, rows)
		fmt.Printf("angle=%d ", a)
		cpu := measure()
		ref := frame
		t := time.Now()
		check(startGPU())
		compose()
		cold := time.Since(t)
		if gpu == nil {
			panic("gpu failed")
		}
		warm := measure()
		var bad, worst int
		for i, v := range frame {
			for b := 0; b < 24; b += 8 {
				delta := int(v>>b&255) - int(ref[i]>>b&255)
				worst = max(worst, delta, -delta)
				if delta > 1 || delta < -1 {
					bad++
					break
				}
			}
		}
		fmt.Printf("CPU %v GPU cold %v warm %v batches %d mismatched %d max %d\n", cpu, cold, warm, gpu.batches, bad, worst)
		gpu.child.Process.Kill()
		clear(gpu.pages)
		compose()
		if gpu != nil || frame != ref {
			panic("fallback failed")
		}
		fmt.Println("CPU fallback OK")
		if bad != 0 {
			os.Exit(1)
		}
	}
}

const rendererFile = "/etc/acroshift-renderer"

var requested string

func rendererStatus() {
	status := "cpu"
	if gpu != nil {
		status = fmt.Sprintf("gpu / Adreno 220 / %d atlas batches", gpu.batches)
	}
	os.WriteFile("/run/acroshift-renderer", []byte(status+"\n"), 0644)
}

func refreshRenderer() bool {
	mode := read(rendererFile)
	if mode == requested {
		return false
	}
	requested = mode
	if gpu != nil {
		gpu.close()
		gpu = nil
	}
	if mode == "gpu" {
		if err := startGPU(); err != nil {
			fmt.Println("GPU unavailable", err)
		}
	}
	rendererStatus()
	return true
}
