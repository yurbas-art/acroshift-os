package main

import (
	"bufio"
	_ "embed"
	"encoding/binary"
	"fmt"
	"github.com/creack/pty"
	vt "github.com/hinshun/vt10x"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

//go:embed glyphs
var font []byte

const stride = 736
const dir = "/sys/class/graphics/fb0/"
const led = "/sys/class/leds/lcd-backlight/brightness"
const bg = 0x061636
const white = 0xf1f7ff
const dim = 0xb5d3ff
const mint = 0x64d7ff

var v [40]uint32
var fd int
var frame [stride * 1280]uint32
var mem []byte

func check(e error) {
	if e != nil {
		panic(e)
	}
}
func read(p string) string { b, _ := os.ReadFile(p); return strings.TrimSpace(string(b)) }
func num(s string) int     { i, _ := strconv.Atoi(s); return i }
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
func main() {
	if len(os.Args) == 2 && os.Args[1] == "--bench-gpu" {
		benchGPU()
		return
	}
	if len(os.Args) < 2 || os.Args[1] != "daemon" {
		return
	}
	if read(dir+"stride") != "2944" || read(dir+"bits_per_pixel") != "32" {
		panic("unexpected framebuffer")
	}
	var e error
	fd, e = syscall.Open("/dev/fb0", syscall.O_RDWR, 0)
	check(e)
	defer syscall.Close(fd)
	ioctl(0x4600, uintptr(unsafe.Pointer(&v[0])))
	fmt.Println("fb", v[:20])
	if v[0] != 720 || v[1] != 1280 || v[6] != 32 || v[9] != 8 || v[12] != 8 || v[15] != 8 {
		panic("unexpected mode")
	}
	mem, e = syscall.Mmap(fd, 0, stride*1280*4, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	check(e)
	v[4] = 0
	v[5] = 0
	v[21] = 0
	ioctl(0x4611, 0)
	check(os.WriteFile("/tmp/lcd.pid", []byte(strconv.Itoa(os.Getpid())), 0600))
	defer os.Remove("/tmp/lcd.pid")
	refreshRenderer()
	defer func() {
		if gpu != nil {
			gpu.close()
		}
	}()
	run()
}

var under = bg

type point struct{ x, y int }
type button struct {
	x, y, w, h   int
	label, value string
}

var keys []button
var shift, ctrl, sym, ru, menu, confirm bool
var last string
var stamp time.Time
var brightness = 80
var term vt.Terminal
var master *os.File
var custom string
var on = true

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
		newID := -1
		for {
			if _, e := io.ReadFull(f, b[:]); e != nil {
				return
			}
			t := binary.LittleEndian.Uint16(b[8:])
			code := binary.LittleEndian.Uint16(b[10:])
			v := int(int32(binary.LittleEndian.Uint32(b[12:])))
			if t == 1 && code == 116 && v == 1 {
				out <- point{-1, 0}
			}
			if t == 3 {
				if code == 47 {
					slot = v
				}
				if slot < 0 || slot >= 10 {
					continue
				}
				switch code {
				case 57:
					down[slot] = v >= 0
					if v >= 0 {
						newID = slot
					}
				case 53:
					pos[slot].x = v
				case 54:
					pos[slot].y = v
				}
			}
			if name == "clearpad" && t == 0 && code == 0 && newID < 0 && slot == 0 {
				if down[0] {
					out <- point{-3, pos[0].x*1280 + pos[0].y}
				} else {
					out <- point{-2, 0}
				}
			}
			if t == 0 && code == 0 && newID >= 0 {
				if down[newID] {
					out <- pos[newID]
				}
				newID = -1
			}
		}
	}
}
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
func compose() {
	keys = keys[:0]
	box(0, 0, viewW(), viewH(), bg)
	panelText(16, 23, 1, mint, "AcroShift OS")
	panelText(345, 23, 1, dim, read("/sys/class/power_supply/bq27520/capacity")+"%")
	if menu || custom != "" {
		btn(460, 0, 255, 76, "Терминал", "BACK")
		if custom != "" {
			for i, l := range strings.Split(custom, "\n") {
				if i >= 35 {
					break
				}
				text(16, 94+32*i, 1, white, l)
			}
		} else {
			panelText(29, 125, 2, white, "Alpine "+read("/etc/alpine-release"))
			panelText(29, 216, 1, mint, "Qualcomm MSM8260  /  2 x 1.51 GHz")
			panelText(29, 285, 1, dim, "Время работы: "+strings.Split(read("/proc/uptime"), ".")[0]+" c")
			panelText(29, 342, 1, dim, "Система на microSD  -  ext4")
			panelText(29, 436, 1, white, fmt.Sprintf("Яркость  %d / 255", brightness))
			btn(20, 494, 335, 116, "Темнее", "DIM")
			btn(365, 494, 335, 116, "Ярче", "BRIGHT")
			btn(20, 625, 680, 106, "Погасить экран", "SLEEP")
			btn(20, 752, 680, 106, "Повернуть экран", "ROTATE")
			if confirm {
				action := "Да, загрузить Android"
				if shutdown {
					action = "Да, выключить"
				}
				panelText(29, 913, 1, white, "Сохраните открытые файлы.")
				btn(20, 980, 680, 120, action, "REBOOT")
				btn(20, 1110, 680, 110, "Отмена", "CANCEL")
			} else {
				btn(20, 908, 680, 115, "Вернуться в Android", "ASK")
				btn(20, 1040, 680, 115, "Выключить", "OFF")
			}
		}
	} else {
		btn(460, 0, 255, 76, "Меню", "MENU")
		box(0, 0, 454*viewW()/720, 76*viewH()/1280, bg)
		console()
	}
	present()
}
func render() {
	old := gpu
	batches := 0
	if old != nil {
		batches = old.batches
	}
	compose()
	if gpu != old || (gpu != nil && batches != gpu.batches) {
		rendererStatus()
	}
	copy(mem, unsafe.Slice((*byte)(unsafe.Pointer(&frame[0])), len(mem)))
	ioctl(0x4606, uintptr(unsafe.Pointer(&v[0])))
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
func run() {
	input := make(chan point, 32)
	go events("clearpad", input)
	go events("pmic8xxx_pwrkey", input)
	cmd := exec.Command("/bin/ash", "-c", "fastfetch; exec /bin/ash -i")
	cmd.Dir = "/root"
	cmd.Env = []string{"HOME=/root", "PATH=/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin", "TERM=xterm", "LANG=C.UTF-8", "PS1=acroshift:\\w # "}
	var err error
	master, err = pty.StartWithSize(cmd, &pty.Winsize{Rows: 20, Cols: 43})
	check(err)
	defer master.Close()
	term = vt.New(vt.WithSize(43, 20), vt.WithWriter(master))
	rotation = angle()
	resize()
	origin := point{0, -1}
	changed := make(chan bool, 1)
	quit := make(chan bool)
	go func() {
		br := bufio.NewReader(master)
		for term.Parse(br) == nil {
			select {
			case changed <- true:
			default:
			}
		}
		cmd.Wait()
		close(quit)
	}()
	checkTick := time.NewTicker(time.Second)
	paint := time.NewTicker(40 * time.Millisecond)
	// The LT26w framebuffer pan blocks until the next display refresh.
	animation := make(chan struct{})
	close(animation)
	active := time.Now()
	if _, err := os.Stat("/etc/acroshift-desktop"); err == nil {
		openHome()
	}
	dirty := true
	light(brightness)
	for {
		var next <-chan struct{}
		if scene != nil && on {
			next = animation
		}
		select {
		case <-quit:
			return
		case p := <-input:
			if desk != nil {
				if p.x == -1 {
					on = !on
					if on {
						light(brightness)
						desk.full = true
						desk.measured = time.Now()
						desk.frames = 0
						scene.first = time.Now()
						scene.totalFrames = 0
						scene.submits = 0
					} else {
						light(0)
					}
				} else if on {
					desk.tap(p)
				}
			} else if scene != nil {
				if p.x == -1 {
					auroraCommand("stop")
				} else {
					scene.tap(p)
				}
			} else if on && p.x >= 0 && !menu && custom == "" && logical(p).x < 185 && logical(p).y < 76 {
				openHome()
			} else if p.x == -1 {
				on = !on
			} else if on {
				gesture(p, &origin)
			}
			active = time.Now()
			dirty = true
		case <-changed:
			dirty = true
		case <-checkTick.C:
			if c := read("/run/desktop.cmd"); c != "" {
				os.Remove("/run/desktop.cmd")
				deskCommand(c)
				active = time.Now()
				dirty = true
			}
			if desk != nil && on && time.Since(active) > 3*time.Minute {
				on = false
				light(0)
			}
			if scene != nil && read("/tmp/lcd.cmd") == "stop" {
				os.Remove("/tmp/lcd.cmd")
				return
			}
			if s := read("/run/aurora.cmd"); s != "" {
				os.Remove("/run/aurora.cmd")
				auroraCommand(s)
				dirty = true
				active = time.Now()
			}
			if desk == nil && scene != nil && time.Since(scene.start) > 120*time.Second {
				auroraCommand("stop")
				dirty = true
			}
			if scene != nil {
				continue
			}
			refreshAngle()
			if refreshRenderer() {
				dirty = true
			}
			if activeRedraw {
				dirty = true
				activeRedraw = false
			}
			s := read("/tmp/lcd.txt")
			if s != custom {
				custom = s
				dirty = true
			}
			if cmd := read("/tmp/lcd.cmd"); cmd != "" {
				os.Remove("/tmp/lcd.cmd")
				active = time.Now()
				switch cmd {
				case "stop":
					return
				case "off":
					on = false
				case "on":
					on = true
				default:
					if n := num(cmd); n > 0 && n <= 255 {
						brightness = n
						on = true
					}
				}
				dirty = true
			}
			if on && time.Since(active) > 3*time.Minute {
				on = false
				dirty = true
			}
			if menu || time.Since(active) < 2*time.Second || active.Second() == time.Now().Second() {
				dirty = true
			}
		case <-next:
			if desk != nil {
				desk.paint(scene)
			} else {
				scene.paint()
			}
		case <-paint.C:
			if scene != nil {
				continue
			}
			if last != "" && time.Since(stamp) > 115*time.Millisecond {
				last = ""
				dirty = true
			}
			if dirty {
				if on {
					render()
					if num(read(led)) != brightness {
						light(brightness)
					}
				} else if read(led) != "0" {
					light(0)
				}
				dirty = false
			}
		}
	}
}
