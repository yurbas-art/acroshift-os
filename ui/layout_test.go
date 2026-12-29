package main

import "testing"

func TestPanelGlyphs(t *testing.T) {
	defer func() { landscape = false; rotation = 0 }()
	for _, a := range []int{0, 90, 180, 270} {
		rotation = a
		landscape = a == 90 || a == 270
		keys = nil
		keyboard()
		btn(190, 0, 246, 76, "Скрыть", "KEYS")
		btn(460, 0, 255, 76, "Меню", "MENU")
		for _, k := range keys {
			x, y, w, h := panelRect(k.x, k.y, k.w, k.h)
			if x < 0 || y < 0 || x+w > viewW() || y+h > viewH() || w < 16*len([]rune(k.label)) || h < 32 {
				t.Fatal(a, k)
			}
			u, v := x+w/2, y+h/2
			p := []point{{u, v}, {719 - v, u}, {719 - u, 1279 - v}, {v, 1279 - u}}[a/90]
			q := logical(p)
			if q.x < k.x || q.x >= k.x+k.w || q.y < k.y || q.y >= k.y+k.h {
				t.Fatal(a, k, q)
			}
		}
		pixels = [1280 * 1280]uint32{}
		label(0, 0, 185*viewW()/720, 76*viewH()/1280, "AcroShift", mint, 1)
		present()
		for j := 0; j < 32; j++ {
			for i := 0; i < 144; i++ {
				u, v := (185*viewW()/720-144)/2+i, (76*viewH()/1280-32)/2+j
				p := []point{{u, v}, {719 - v, u}, {719 - u, 1279 - v}, {v, 1279 - u}}[a/90]
				if frame[p.y*stride+p.x] != pixels[v*1280+u] {
					t.Fatalf("resampled at %d", a)
				}
			}
		}
	}
}

func referencePresent() {
	for y := 0; y < 1280; y++ {
		for x := 0; x < 720; x++ {
			u, w := x, y
			switch rotation {
			case 90:
				u, w = y, 719-x
			case 180:
				u, w = 719-x, 1279-y
			case 270:
				u, w = 1279-y, x
			}
			if landscape && (menu || custom != "" || w < 46 || (!hidden && w >= 405)) {
				// Panel glyphs already use native screen coordinates.
				frame[y*stride+x] = pixels[w*1280+u]
			} else if landscape {
				if hidden {
					u, w = u*1408/1280, 46+(w-46)*800/674
				}
				frame[y*stride+x] = terminalFrame[w*1408+u]
			} else {
				frame[y*stride+x] = pixels[w*1280+u]
			}
		}
	}
}

func TestCompositor(t *testing.T) {
	defer func() { rotation = 0; landscape = false; hidden = false; menu = false }()
	for i := range pixels {
		pixels[i] = uint32(i)
	}
	for i := range terminalFrame {
		terminalFrame[i] = uint32(i + 3000000)
	}
	for _, a := range []int{0, 90, 180, 270} {
		rotation = a
		landscape = a == 90 || a == 270
		for mode := 0; mode < 3; mode++ {
			hidden = mode == 1
			menu = mode == 2
			referencePresent()
			want := frame
			clear(frame[:])
			present()
			if frame != want {
				t.Fatalf("rotation=%d mode=%d", a, mode)
			}
		}
	}
}
