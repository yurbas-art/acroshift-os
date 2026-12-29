package main

import (
	"os"
	"os/exec"
	"strings"
	"time"
)

type button struct {
	x, y, w, h   int
	label, value string
}

var keys []button
var shift, ctrl, sym, ru, menu, confirm bool
var last string
var stamp time.Time
var brightness = 80

func label(x, y, w, h int, s string, c, z int) {
	text(x+(w-len([]rune(s))*16*z)/2, y+(h-32*z)/2, z, c, s)
}

func btn(x, y, w, h int, l, val string) {
	if y >= 720 && !menu && custom == "" {
		left, right := 44+x*632/720, 44+(x+w)*632/720
		top, bottom := y, y+h
		if y == 1174 {
			bottom = 1252
		}
		x, y, w, h = left, top, right-left, bottom-top
		if left == 44 {
			left = 0
		}
		if right == 676 {
			right = 720
		}
		if top == 1174 {
			bottom = 1280
		}
		keys = append(keys, button{left, top, right - left, bottom - top, l, val})
	} else {
		keys = append(keys, button{x, y, w, h, l, val})
	}
	x, y, w, h = panelRect(x, y, w, h)
	color := 0x12366a
	fg := white
	if val == "ENTER" || val == "MENU" || val == "BACK" {
		color = 0x1253a1
		fg = mint
	}
	if val == "CTRL" && ctrl || val == "SHIFT" && shift || val == "SYM" && sym {
		color = 0x1266bd
	}
	if last == val && time.Since(stamp) < 115*time.Millisecond {
		color = 0x347ed5
	}
	box(x+3, y+4, w-6, h-8, color)
	under = color
	z := 1
	if len([]rune(l)) == 1 && w >= 48 && h >= 72 {
		z = 2
	}
	label(x, y, w, h, l, fg, z)
	under = bg
}

func row(y int, s string) {
	a := strings.Fields(s)
	for i, k := range a {
		v := k
		switch k {
		case "Shift":
			k = "Sh"
			v = "SHIFT"
		case "Del":
			v = "DEL"
		case "Enter":
			v = "ENTER"
		}
		if shift && len([]rune(k)) == 1 {
			k = strings.ToUpper(k)
			v = k
		}
		x := 720 * i / len(a)
		btn(x, y, 720*(i+1)/len(a)-x, 94, k, v)
	}
}

func keyboard() {
	for i, k := range []string{"Esc", "Tab", "Ctrl", "^C", "<", "Up", "Dn", ">"} {
		btn(i*90, 720, 90, 78, k, strings.ToUpper(k))
	}
	if sym {
		row(798, "! @ # $ % ^ & * ( )")
		row(892, "- _ + = [ ] { } < >")
		row(986, "~ ` ' \" : ; | \\ ? !")
		row(1080, "Shift / . , $ & * Del")
	} else {
		row(798, "1 2 3 4 5 6 7 8 9 0")
		if ru {
			row(892, "й ц у к е н г ш щ з х ъ")
			row(986, "ф ы в а п р о л д ж э ё")
			row(1080, "Shift я ч с м и т ь б ю Del")
		} else {
			row(892, "q w e r t y u i o p")
			row(986, "a s d f g h j k l")
			row(1080, "Shift z x c v b n m Del")
		}
	}
	lang := "РУ"
	if ru {
		lang = "EN"
	}
	sy := "#+="
	if sym {
		sy = "ABC"
	}
	btn(0, 1174, 98, 100, sy, "SYM")
	btn(98, 1174, 80, 100, lang, "LANG")
	btn(178, 1174, 72, 100, "/", "/")
	btn(250, 1174, 188, 100, "Space", " ")
	btn(438, 1174, 72, 100, ".", ".")
	btn(510, 1174, 72, 100, "-", "-")
	btn(582, 1174, 138, 100, "Enter", "ENTER")
}

func tap(p point) {
	for _, k := range keys {
		if p.x < k.x || p.y < k.y || p.x >= k.x+k.w || p.y >= k.y+k.h {
			continue
		}
		last = k.value
		stamp = time.Now()
		s := last
		switch s {
		case "MENU":
			menu = true
			return
		case "BACK":
			menu = false
			confirm = false
			custom = ""
			os.Remove("/tmp/lcd.txt")
			return
		case "BRIGHT":
			brightness = min(255, brightness+25)
			return
		case "DIM":
			brightness = max(10, brightness-25)
			return
		case "SLEEP":
			on = false
			return
		case "KEYS":
			hidden = !hidden
			resize()
			return
		case "ROTATE":
			changeAngle()
			return
		case "OFF":
			shutdown = true
			confirm = true
			return
		case "ASK":
			shutdown = false
			confirm = true
			return
		case "CANCEL":
			confirm = false
			return
		case "REBOOT":
			if confirm {
				path := "/usr/local/bin/android"
				if shutdown {
					path = "/usr/local/bin/off"
				}
				exec.Command(path).Run()
			}
			return
		case "SHIFT":
			shift = !shift
			return
		case "CTRL":
			ctrl = !ctrl
			return
		case "LANG":
			ru = !ru
			sym = false
			shift = false
			return
		case "SYM":
			sym = !sym
			shift = false
			return
		case "DEL":
			s = "\x7f"
		case "ENTER":
			s = "\r"
		case "TAB":
			s = "\t"
		case "ESC":
			s = "\x1b"
		case "^C":
			s = "\x03"
		case "<":
			if p.y < 798 {
				s = "\x1b[D"
			}
		case ">":
			if p.y < 798 {
				s = "\x1b[C"
			}
		case "UP":
			s = "\x1b[A"
		case "DN":
			s = "\x1b[B"
		}
		if ctrl && len(s) == 1 {
			s = string([]byte{s[0] & 31})
		}
		shift = false
		ctrl = false
		scroll = 0
		master.Write([]byte(s))
		return
	}
}
