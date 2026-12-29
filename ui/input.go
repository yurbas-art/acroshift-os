package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"strconv"
)

type point struct{ x, y int }

// Negative x values distinguish controls from screen coordinates.
const (
	powerKey  = -1
	touchEnd  = -2
	touchMove = -3
)

const (
	evSync     = 0
	evKey      = 1
	evAbs      = 3
	keyPower   = 116
	absSlot    = 47
	absX       = 53
	absY       = 54
	trackingID = 57
)

func events(name string, out chan point) {
	for i := 0; i < 32; i++ {
		n := "event" + strconv.Itoa(i)
		if read("/sys/class/input/"+n+"/device/name") != name {
			continue
		}
		f, e := os.Open("/dev/input/" + n)
		check(e)
		defer f.Close()
		fmt.Println(name, n)
		var b [16]byte
		var pos [10]point
		var down [10]bool
		slot := 0
		pendingSlot := -1
		for {
			if _, e := io.ReadFull(f, b[:]); e != nil {
				return
			}
			t := binary.LittleEndian.Uint16(b[8:])
			code := binary.LittleEndian.Uint16(b[10:])
			v := int(int32(binary.LittleEndian.Uint32(b[12:])))
			if t == evKey && code == keyPower && v == 1 {
				out <- point{powerKey, 0}
			}
			if t == evAbs {
				if code == absSlot {
					slot = v
				}
				if slot < 0 || slot >= len(pos) {
					continue
				}
				switch code {
				case trackingID:
					down[slot] = v >= 0
					if v >= 0 {
						pendingSlot = slot
					}
				case absX:
					pos[slot].x = v
				case absY:
					pos[slot].y = v
				}
			}
			if name == "clearpad" && t == evSync && code == 0 && pendingSlot < 0 && slot == 0 {
				if down[0] {
					out <- point{touchMove, pos[0].x*1280 + pos[0].y}
				} else {
					out <- point{touchEnd, 0}
				}
			}
			if t == evSync && code == 0 && pendingSlot >= 0 {
				if down[pendingSlot] {
					out <- pos[pendingSlot]
				}
				pendingSlot = -1
			}
		}
	}
}

func handleInput(p point, origin *point) {
	if p.x == powerKey {
		switch {
		case desk != nil:
			desk.toggleScreen()
		case scene != nil:
			auroraCommand("stop")
		default:
			on = !on
		}
		return
	}
	switch {
	case desk != nil:
		if on {
			desk.tap(p)
		}
	case scene != nil:
		scene.tap(p)
	case on:
		if p.x >= 0 && !menu && custom == "" {
			pos := logical(p)
			if pos.x < 185 && pos.y < 76 {
				openHome()
				return
			}
		}
		gesture(p, origin)
	}
}
