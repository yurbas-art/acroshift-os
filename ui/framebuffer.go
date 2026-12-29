package main

import (
	_ "embed"
	"fmt"
	"os"
	"strconv"
	"syscall"
	"unsafe"
)

//go:embed glyphs
var font []byte

// The visible row is 720 pixels wide. fb0 pads each row to 736.
const stride = 736
const dir = "/sys/class/graphics/fb0/"
const led = "/sys/class/leds/lcd-backlight/brightness"
const bg = 0x061636
const white = 0xf1f7ff
const dim = 0xb5d3ff
const mint = 0x64d7ff

var screenInfo [40]uint32
var fd int
var frame [stride * 1280]uint32
var mem []byte

func ioctl(c uintptr, p uintptr) {
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), c, p)
	if e != 0 {
		fmt.Println("ioctl", c, e)
	}
}

// Four swatches on this LT26w confirmed R,G,B,X in little-endian memory.
func rgb(c int) uint32 {
	return uint32(c>>16&255|c&0xff00|(c&255)<<16) | 0xff000000
}

func box(x, y, w, h, c int) {
	color := rgb(c)
	dest, pitch := pixels[:], 1280
	if scene != nil {
		dest, pitch = frame[:], stride
	}
	if terminalDrawing {
		dest, pitch = terminalFrame[:], 1408
	}
	if w == 1 && h == 1 {
		dest[y*pitch+x] = color
		return
	}
	off := y*pitch + x
	line := dest[off : off+w]
	for i := range line {
		line[i] = color
	}
	for j := 1; j < h; j++ {
		off += pitch
		copy(dest[off:off+w], line)
	}
}

func text(x, y, z, c int, s string) {
	for _, r := range s {
		if (!terminalDrawing && (x+16*z > viewW() || y+32*z > viewH())) || (terminalDrawing && (x+16*z > 1408 || y+32*z > 900)) {
			return
		}
		switch {
		case r == '─' || r == '━' || r == '═':
			r = '-'
		case r == '│' || r == '┃' || r == '║':
			r = '|'
		case r >= 0x2500 && r <= 0x257f:
			r = '+'
		case r >= 0x2580 && r <= 0x259f:
			r = '#'
		case r == 0x2800:
			r = ' '
		case r > 0x2800 && r <= 0x28ff:
			r = '*'
		}
		n := int(r) - 32
		if r >= 1024 && r < 1120 {
			n = int(r) - 1024 + 95
		} else if n < 0 || n > 94 {
			n = 31
		}
		if gpu != nil && gpu.blit(n, x, y, z, c) {
			x += 16 * z
			continue
		}
		for j, a := range font[n*512 : (n+1)*512] {
			if a == 0 {
				continue
			}
			k := int(a)
			color := 0
			for shift := 0; shift < 24; shift += 8 {
				color |= (((c>>shift&255)*k + (under>>shift&255)*(255-k)) / 255) << shift
			}
			box(x+j%16*z, y+j/16*z, z, z, color)
		}
		x += 16 * z
	}
}

func light(x int) {
	e := os.WriteFile(led, []byte(strconv.Itoa(x)+"\n"), 0600)
	if e != nil {
		fmt.Println(e)
	}
}

var under = bg

// Copy only the rows that changed. On the LT26w, panning also waits for
// the display refresh, so Aurora measures the two operations separately.
func copyRows(first, end int) {
	const rowBytes = stride * 4
	src := unsafe.Slice((*byte)(unsafe.Pointer(&frame[0])), len(mem))
	copy(mem[first*rowBytes:end*rowBytes], src[first*rowBytes:end*rowBytes])
}

func panDisplay() {
	const fbPanDisplay = 0x4606
	ioctl(fbPanDisplay, uintptr(unsafe.Pointer(&screenInfo[0])))
}
