package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"time"
	"unsafe"
)

// Exercise the live terminal renderer, bypassing page reuse for animated colours.
type auroraScene struct {
	first           time.Time
	totalFrames     int
	redraw          bool
	cost            [4]float64
	sheets          [3]page
	raw             [256 * 64]uint32
	start, last     time.Time
	cpu             bool
	frames, submits int
	fps             float64
	load            string
}

const ink = 0x050e21

var scene *auroraScene

func (a *auroraScene) selectCPU(cpu bool) {
	a.redraw = true
	a.cpu = cpu || gpu == nil
	a.last = time.Now()
	a.first = a.last
	a.totalFrames = 0
	a.cost = [4]float64{}
	a.frames, a.submits, a.fps = 0, 0, 0
	a.load = "n/a"
}

func auroraCommand(cmd string) {
	switch cmd {
	case "start":
		desk = nil
		scene = &auroraScene{start: time.Now()}
		scene.selectCPU(false)
		on = true
		light(brightness)
	case "stop":
		if fromHome {
			openHome()
			return
		}
		desk = nil
		scene = nil
		rendererStatus()
		os.WriteFile("/run/aurora.stats", []byte("stopped\n"), 0644)
	case "cpu", "gpu":
		if scene != nil {
			scene.selectCPU(cmd == "cpu")
		}
	}
}

func (a *auroraScene) tap(p point) {
	if p.x < 0 || p.y < 1125 {
		return
	}
	if p.x >= 490 {
		auroraCommand("stop")
		return
	}
	a.selectCPU(p.x >= 245)
}

func (a *auroraScene) paint() {
	begin := time.Now()
	t := time.Since(a.start).Seconds()
	// The demo is portrait regardless of the console's saved rotation.
	savedRot, savedLandscape := rotation, landscape
	rotation, landscape = 0, false
	savedUnder := under
	under = ink
	full := a.redraw
	update := full || a.frames == 0
	a.redraw = false
	if full {
		box(0, 0, 720, 1280, ink)
	} else {
		box(40, 150, 640, 788, ink)
	}
	// Draw the HUD on CPU so it never contributes to the submission count.
	device := gpu
	gpu = nil
	if full {
		text(32, 34, 1, 0x81b3dc, "ACROSHIFT  /  GLYPH LAB")
		text(32, 81, 2, white, "A U R O R A")
	}
	if update {
		box(518, 93, 144, 32, ink)
		text(518, 93, 1, mint, fmt.Sprintf("%5.1f FPS", a.fps))
	}
	gpu = device
	if gpu == nil {
		a.cpu = true
	}
	var shades [3]int
	for layer := range shades {
		f := 0.5 + 0.5*math.Sin(t*1.6+float64(layer)*2.1)
		shades[layer] = [3]int{0x8054ff + int(95*f)<<16, 0x008cff + int(106*f)<<8, 0x37ffd0 + int(145*f)<<16}[layer]
	}
	if !a.cpu {
		pt := time.Now()
		if err := a.palette(shades); err != nil {
			fmt.Println("aurora GPU fallback:", err)
			gpu.close()
			gpu = nil
			a.selectCPU(true)
		} else {
			a.submits++
			a.cost[0] += time.Since(pt).Seconds() * 1000
		}
	}
	r := ribbons{a, t, shades}
	if a.cpu {
		// CPU text uses the shared font renderer. Keep it on the UI goroutine.
		saved := gpu
		gpu = nil
		r.auroraColumns(0, 40)
		gpu = saved
	} else {
		painters.split(0, 40, r.auroraColumns)
	}
	device = gpu
	gpu = nil
	mode := "ADRENO 220"
	if a.cpu {
		mode = "CPU"
	}
	if full {
		box(32, 938, 656, 2, 0x244363)
		text(32, 964, 1, white, mode)
	}
	if update {
		box(388, 964, 320, 32, ink)
		box(32, 1020, 400, 32, ink)
		text(388, 964, 1, dim, "KGSL BUSY  "+a.load)
		text(32, 1020, 1, mint, fmt.Sprintf("GPU BATCHES   %07d", a.submits))
	}
	if full {
		text(32, 1064, 1, dim, "16x32 GLYPHS  /  LIVE PALETTE")
		for i, name := range []string{"GPU", "CPU", "EXIT"} {
			col := 0x153156
			if (i == 0 && !a.cpu) || (i == 1 && a.cpu) {
				col = 0x096897
			}
			box(28+224*i, 1135, 212, 105, col)
			under = col
			label(28+224*i, 1135, 212, 105, name, white, 2)
		}
	}
	under = savedUnder
	gpu = device
	rotation, landscape = savedRot, savedLandscape
	beforeCopy := time.Now()
	switch {
	case full:
		copyAnimatedRows(0, 1280)
	case update:
		copyAnimatedRows(93, 1052)
	default:
		copyAnimatedRows(150, 938)
	}
	beforePan := time.Now()
	panDisplay()
	a.cost[1] += beforeCopy.Sub(begin).Seconds() * 1000
	a.cost[2] += beforePan.Sub(beforeCopy).Seconds() * 1000
	a.cost[3] += time.Since(beforePan).Seconds() * 1000
	a.frames++
	a.totalFrames++
	if elapsed := time.Since(a.last).Seconds(); elapsed >= 1 {
		a.fps = float64(a.frames) / elapsed
		a.frames = 0
		a.last = time.Now()
		var busy, total int64
		a.load = "n/a"
		if _, e := fmt.Sscan(read("/sys/class/kgsl/kgsl-3d0/gpubusy"), &busy, &total); e == nil && total > 0 && busy >= 0 && busy <= total {
			a.load = fmt.Sprintf("%.1f%%", 100*float64(busy)/float64(total))
		}
		s := fmt.Sprintf("%s %.1f FPS batches=%d busy=%s mean=%.2f frames=%d\n", mode, a.fps, a.submits, a.load, float64(a.totalFrames)/time.Since(a.first).Seconds(), a.totalFrames)
		n := float64(a.totalFrames)
		s += fmt.Sprintf("ms/frame: compose %.2f (palette %.2f), copy %.2f, pan %.2f\n", a.cost[1]/n, a.cost[0]/n, a.cost[2]/n, a.cost[3]/n)
		os.WriteFile("/run/aurora.stats", []byte(s), 0644)
	}
}

const symbols = ".:;+=*#%@"

// Submit exactly the 27 coloured glyphs used by this frame in one KGSL batch.
func (a *auroraScene) palette(shades [3]int) error {
	g := gpu
	timer := time.AfterFunc(2*time.Second, func() { g.child.Process.Kill() })
	defer timer.Stop()
	const count = 3 * len(symbols)
	var req [4 + count*12]byte
	put := binary.LittleEndian.PutUint32
	put(req[:], uint32(count))
	for i := 0; i < count; i++ {
		put(req[4+i*12:], uint32(symbols[i%len(symbols)]-32))
		put(req[8+i*12:], uint32(shades[i/len(symbols)]))
		put(req[12+i*12:], ink)
	}
	if _, err := g.in.Write(req[:]); err != nil {
		return err
	}
	if _, err := io.ReadFull(g.out, unsafe.Slice((*byte)(unsafe.Pointer(&a.raw[0])), len(a.raw)*4)); err != nil {
		return err
	}
	for i := 0; i < count; i++ {
		glyph := &a.sheets[i/len(symbols)][symbols[i%len(symbols)]-32]
		for y := 0; y < 32; y++ {
			src := (i/16*32+y)*256 + i%16*16
			copy(glyph[16*y:16*y+16], a.raw[src:src+16])
		}
	}
	g.batches++
	return nil
}

func (r ribbons) auroraColumns(first, end int) {
	a, t, shades := r.scene, r.t, r.shades
	for layer, shade := range shades {

		// A ribbon of 40 columns follows a pair of travelling waves.
		for col := first; col < end; col++ {
			x := float64(col) / 39
			phase := x*6.28 + t*.92 + float64(layer)*1.74
			mid := 539 + 155*math.Sin(phase) + 77*math.Cos(phase*1.8-t*1.45)
			span := 2 + int(2.4*(1+math.Sin(phase*1.4-t*.66)))
			// Keep the full ribbon inside the animated viewport, including its tips.
			center := max(150+span*32, min(938-(span+1)*32, int(mid)))
			for j := -span; j <= span; j++ {
				d := math.Abs(float64(j)) / float64(span+1)
				z := int((1-d)*7 + .95*math.Sin(phase*3+float64(j)+t*3))
				ch := symbols[min(8, max(0, z))]
				y := center + j*32
				if a.cpu {
					text(40+col*16, y, 1, shade, string(ch))
				} else {
					glyph := &a.sheets[layer][ch-32]
					off := y*stride + 40 + col*16
					for k := 0; k < 512; k += 16 {
						copy(frame[off:off+16], glyph[k:k+16])
						off += stride
					}
				}
			}
		}
	}
}
