package main

import (
	"github.com/creack/pty"
	vt "github.com/hinshun/vt10x"
	"os"
	"strconv"
)

var rotation, scroll int
var hidden, shutdown bool
var columns, rows = 43, 20
var landscape bool
var pixels [1280 * 1280]uint32
var terminalDrawing bool

func resize() {
	landscape = rotation == 90 || rotation == 270
	columns, rows = 43, 20
	if hidden {
		rows = 37
	}
	if landscape {
		columns, rows = 78, 10
		if hidden {
			columns, rows = 86, 25
		}
	}
	term.Resize(columns, rows)
	pty.Setsize(master, &pty.Winsize{Rows: uint16(rows), Cols: uint16(columns)})
	scroll = 0
}

func angle() int {
	a, _ := strconv.Atoi(read("/etc/hikari-angle"))
	if a == 90 || a == 180 || a == 270 {
		return a
	}
	return 0
}

func present() {
	if rotation == 0 {
		for y := 0; y < 1280; y++ {
			copy(frame[y*stride:y*stride+720], pixels[y*1280:y*1280+720])
		}
		return
	}
	if rotation == 180 {
		for y := 0; y < 1280; y++ {
			row := pixels[(1279-y)*1280:][:720]
			dst := frame[y*stride:][:720]
			for i := range dst {
				dst[i] = row[719-i]
			}
		}
		return
	}
	// Select source rows once and transpose in strips to keep reads local.
	var source [720][]uint32
	var scaled [720]bool
	for x := 0; x < 720; x++ {
		w := x
		if rotation == 90 {
			w = 719 - x
		}
		if menu || custom != "" || w < 46 || (!hidden && w >= 405) {
			source[x] = pixels[w*1280:][:1280]
		} else {
			if hidden {
				w = 46 + (w-46)*800/674
				scaled[x] = true
			}
			source[x] = terminalFrame[w*1408:][:1408]
		}
	}
	for block := 0; block < 720; block += 16 {
		for y := 0; y < 1280; y++ {
			u := y
			if rotation == 270 {
				u = 1279 - y
			}
			alt := u * 1408 / 1280
			dst := frame[y*stride+block:][:16]
			for j := range dst {
				i := u
				if scaled[block+j] {
					i = alt
				}
				dst[j] = source[block+j][i]
			}
		}
	}
}

var terminalFrame [1408 * 900]uint32

func logical(p point) point {
	switch rotation {
	case 90:
		return point{p.y * 720 / 1280, (719 - p.x) * 1280 / 720}
	case 180:
		return point{719 - p.x, 1279 - p.y}
	case 270:
		return point{(1279 - p.y) * 720 / 1280, p.x * 1280 / 720}
	}
	return p
}

func console() {
	if hidden {
		btn(190, 0, 246, 76, "Клавиатура", "KEYS")
	} else {
		btn(190, 0, 246, 76, "Скрыть", "KEYS")
	}
	if scroll > 0 {
		label(0, 0, 185*viewW()/720, 76*viewH()/1280, "-"+strconv.Itoa(scroll), mint, 1)
	} else {
		label(0, 0, 185*viewW()/720, 76*viewH()/1280, "AcroShift", mint, 1)
	}
	if !hidden {
		keyboard()
	}
	terminalDrawing = landscape
	defer func() { terminalDrawing = false }()
	start := 78
	if landscape {
		start = 46
		box(0, 0, 1408, 900, bg)
	}
	term.Lock()
	defer term.Unlock()
	history := term.History()
	scroll = min(len(history), max(0, scroll))
	palette := []int{dim, 0xff8793, mint, 0xffd791, 0x78baff, 0x84cfff, 0x56deec, white}
	for y := 0; y < rows; y++ {
		for x := 0; x < columns; x++ {
			var g vt.Glyph
			if y < scroll {
				line := history[len(history)-scroll+y]
				if x >= len(line) {
					continue
				}
				g = line[x]
			} else {
				g = term.Cell(x, y-scroll)
			}
			if g.BG < 16 {
				box(16+x*16, start+y*32, 16, 32, palette[int(g.BG)%8])
				under = palette[int(g.BG)%8]
			}
			if g.Char <= 32 {
				under = bg
				continue
			}
			color := white
			if g.FG < 16 {
				color = palette[int(g.FG)%8]
			}
			text(16+x*16, start+y*32, 1, color, string(g.Char))
			under = bg
		}
	}
	cur := term.Cursor()
	if scroll == 0 && term.CursorVisible() && cur.X >= 0 && cur.X < columns && cur.Y >= 0 && cur.Y < rows {
		box(16+cur.X*16, start+cur.Y*32+28, 15, 3, mint)
	}
}

func refreshAngle() {
	if a := angle(); a != rotation {
		rotation = a
		resize()
		activeRedraw = true
	}
}

var activeRedraw bool

func changeAngle() {
	a := (rotation + 90) % 360
	if os.WriteFile("/etc/hikari-angle.new", []byte(strconv.Itoa(a)), 0644) == nil {
		os.Rename("/etc/hikari-angle.new", "/etc/hikari-angle")
	}
	refreshAngle()
}

func gesture(p point, origin *point) {
	if p.x == touchEnd {
		origin.y = -1
		return
	}
	if p.x == touchMove {
		if origin.y < 0 || menu || custom != "" {
			return
		}
		pos := logical(point{p.y / 1280, p.y % 1280})
		step := (pos.y - origin.y) / 32
		if step != 0 {
			scroll = max(0, scroll+step)
			origin.y += step * 32
		}
		return
	}
	p = logical(p)
	origin.y = -1
	if p.y >= 78 && (hidden || p.y < 720) && !menu && custom == "" {
		*origin = p
		return
	}
	tap(p)
}

func viewW() int {
	if landscape {
		return 1280
	}
	return 720
}

func viewH() int {
	if landscape {
		return 720
	}
	return 1280
}

// Transform button bounds before typesetting. Never resample panel text.
func panelRect(x, y, w, h int) (int, int, int, int) {
	l, t := x*viewW()/720, y*viewH()/1280
	return l, t, (x+w)*viewW()/720 - l, (y+h)*viewH()/1280 - t
}

func panelText(x, y, z, c int, s string) {
	if landscape {
		if y == 23 {
			y = 5
		} else {
			y = y * 720 / 1280
		}
		x = x * 1280 / 720
		if z == 2 {
			z = 1
		}
	}
	text(x, y, z, c, s)
}
