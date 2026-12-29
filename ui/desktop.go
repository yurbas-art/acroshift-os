package main

import (
	"fmt"
	"math"
	"net"
	"os"
	"strings"
	"syscall"
	"time"
)

const dockY = 724
const card = 0x101f39
const aqua = 0x50ebd4

const slideDuration = 240 * time.Millisecond

// The order matches the two rows of icons. The terminal has no overlay.
const (
	appTerminal = iota
	appMonitor
	appNetwork
	appAurora
	appTimer
	appSettings
)

var apps = [...]struct {
	command, title string
	color          int
}{
	appTerminal: {"terminal", "Терминал", 0x69daff},
	appMonitor:  {"monitor", "Монитор", 0x55efba},
	appNetwork:  {"network", "Сеть", 0xb09aff},
	appAurora:   {"aurora", "Аврора", 0xff85c4},
	appTimer:    {"timer", "Секундомер", 0xffbf6a},
	appSettings: {"settings", "Настройки", 0x8fadff},
}

type desktopView struct {
	panel                  int
	anim                   time.Time
	closing, full, refresh bool
	slideCount             int
	slideFPS               float64
	visibleHeight          int
	dock, sheet            [stride * (1280 - dockY)]uint32
	battery                int
	ip                     string
	wifi                   bool
	ram, free, uptime      string
	temp                   string
	fps                    float64
	frames                 int
	measured               time.Time
}

var desk *desktopView
var fromHome bool
var watchStart time.Time
var watchTime time.Duration

func elapsedWatch() time.Duration {
	if watchStart.IsZero() {
		return watchTime
	}
	return watchTime + time.Since(watchStart)
}

func openHome() {
	fromHome = false
	menu = false
	confirm = false
	custom = ""
	auroraCommand("start")
	desk = &desktopView{full: true, refresh: true, measured: time.Now()}
	desk.sample()
}

func (d *desktopView) toggleScreen() {
	on = !on
	if !on {
		light(0)
		return
	}
	light(brightness)
	// Exclude screen-off time from both FPS counters.
	d.full = true
	d.measured = time.Now()
	d.frames = 0
	scene.first = d.measured
	scene.totalFrames = 0
	scene.submits = 0
}

func leaveHome() {
	desk = nil
	fromHome = false
	auroraCommand("stop")
	os.WriteFile("/run/desktop.stats", []byte("terminal\n"), 0644)
}

func deskCommand(s string) {
	if s == "terminal" {
		leaveHome()
		on = true
		light(brightness)
		return
	}
	if s == "home" && on && desk != nil && desk.panel != 0 {
		desk.hide()
		return
	}
	openHome()
	for i, app := range apps {
		if app.command == s {
			desk.launch(i)
			return
		}
	}
}

func (d *desktopView) launch(i int) {
	switch i {
	case appTerminal:
		leaveHome()
	case appAurora:
		desk = nil
		auroraCommand("start")
		fromHome = true
	default:
		d.panel = i
		d.sample()
		d.slideCount = 0
		d.anim = time.Now()
		d.closing = false
		d.refresh = true
		d.visibleHeight = 0
	}
}

func (d *desktopView) hide() {
	d.closing = true
	d.slideCount = 0
	d.anim = time.Now()
}

func (d *desktopView) tap(p point) {
	if p.x < 0 || p.x >= 720 {
		return
	}
	if d.panel == 0 {
		if p.y >= 754 && p.y < 1174 {
			d.launch(p.x/240 + 3*((p.y-754)/210))
		}
		return
	}
	if d.closing || time.Since(d.anim) < slideDuration {
		return
	}
	if p.y < dockY || p.y >= 1160 || p.y < 834 && p.x > 590 {
		d.hide()
		return
	}
	switch d.panel {
	case appTimer:
		if p.y > 990 && p.y < 1130 {
			if p.x > 360 {
				watchStart = time.Time{}
				watchTime = 0
			} else if watchStart.IsZero() {
				watchStart = time.Now()
			} else {
				watchTime = elapsedWatch()
				watchStart = time.Time{}
			}
		}
	case appSettings:
		if p.y >= 883 && p.y < 989 {
			if p.x < 360 {
				brightness = max(10, brightness-20)
			} else {
				brightness = min(255, brightness+20)
			}
			light(brightness)
		} else if p.y >= 1010 && p.y < 1135 {
			if p.x < 360 {
				on = false
				light(0)
			} else {
				leaveHome()
				menu = true
				return
			}
		}
	}
	d.refresh = true
}

func (d *desktopView) sample() {
	d.battery = num(read("/sys/class/power_supply/bq27520/capacity"))
	d.wifi = read("/sys/class/net/wlan0/operstate") == "up"
	if d.panel == appNetwork {
		d.ip = "Нет адреса"
		if n, e := net.InterfaceByName("wlan0"); e == nil {
			if list, e := n.Addrs(); e == nil {
				for _, addr := range list {
					if !strings.Contains(addr.String(), ":") {
						d.ip = addr.String()
						break
					}
				}
			}
		}
	}
	if d.panel == appMonitor {
		var info syscall.Sysinfo_t
		if syscall.Sysinfo(&info) == nil {
			d.uptime = fmt.Sprintf("%02d ч %02d мин", info.Uptime/3600, info.Uptime/60%60)
			d.ram = fmt.Sprintf("%d МиБ свободно", uint64(info.Freeram)*uint64(info.Unit)>>20)
		}
		var fs syscall.Statfs_t
		if syscall.Statfs("/", &fs) == nil {
			d.free = fmt.Sprintf("%d МиБ свободно", uint64(fs.Bavail)*uint64(fs.Bsize)>>20)
		}
		d.temp = fmt.Sprintf("%.1f C", float64(num(read("/sys/class/power_supply/semc_battery_data/temp")))/10)
	}
	d.refresh = true
}

func roundBox(x, y, w, h, r, c int) {
	box(x, y+r, w, h-2*r, c)
	for j := 0; j < r; j++ {
		inset := r - int(math.Sqrt(float64(r*r-(r-j-1)*(r-j-1))))
		box(x+inset, y+j, w-2*inset, 1, c)
		box(x+inset, y+h-1-j, w-2*inset, 1, c)
	}
}

func dot(x, y, r, c int) { roundBox(x-r, y-r, 2*r+1, 2*r+1, r, c) }

func stroke(x, y, u, v, r, c int) {
	n := int(math.Hypot(float64(u-x), float64(v-y))) + 1
	for i := 0; i <= n; i += 2 {
		dot(x+(u-x)*i/n, y+(v-y)*i/n, r, c)
	}
}

func icon(i, x, y int) {
	c := apps[i].color
	roundBox(x-65, y-65, 130, 130, 34, c)
	roundBox(x-62, y-62, 124, 124, 32, card)
	line := func(a, b, e, f int) { stroke(x+a, y+b, x+e, y+f, 4, c) }
	switch i {
	case appTerminal:
		line(-31, -22, -9, 0)
		line(-9, 0, -31, 22)
		line(1, 23, 32, 23)
	case appMonitor:
		line(-40, 4, -21, 4)
		line(-21, 4, -10, -29)
		line(-10, -29, 6, 30)
		line(6, 30, 18, -6)
		line(18, -6, 38, -6)
	case appNetwork:
		for _, r := range []float64{28, 48} {
			for j := -40; j <= 40; j++ {
				a := float64(j) / 45
				dot(x+int(r*math.Sin(a)), y+22-int(r*math.Cos(a)), 4, c)
			}
		}
		dot(x, y+21, 6, c)
	case appAurora:
		for j := -3; j <= 3; j++ {
			h := int(19 + 16*math.Sin(float64(j)*1.6))
			line(j*11, -h, j*11, h)
		}
	case appTimer:
		dot(x, y+6, 32, c)
		dot(x, y+6, 25, card)
		line(-9, -36, 9, -36)
		line(0, 6, 10, -10)
	case appSettings:
		for j := -1; j <= 1; j++ {
			line(-33, j*24, 33, j*24)
			dot(x+18-36*j*j, y+j*24, 10, c)
			dot(x+18-36*j*j, y+j*24, 4, card)
		}
	}
}

func (d *desktopView) drawDock() {
	box(0, dockY, 720, 1280-dockY, ink)
	for i, app := range apps {
		x, y := 120+240*(i%3), 832+210*(i/3)
		icon(i, x, y)
		label(x-119, y+72, 238, 44, app.title, white, 1)
	}
	roundBox(270, 1224, 180, 8, 4, 0x567398)
	copy(d.dock[:], frame[dockY*stride:])
}

func (d *desktopView) header() {
	box(0, 0, 720, 300, ink)
	for j := 0; j < 3; j++ {
		stroke(42+j*12, 60, 54+j*12, 36, 3, apps[j].color)
	}
	text(100, 33, 1, white, "AcroShift")
	mode := "GPU"
	if scene.cpu {
		mode = "CPU"
	}
	text(298, 33, 1, aqua, fmt.Sprintf("%s %2.0f FPS", mode, d.fps))
	c := dim
	if d.wifi {
		c = aqua
	}
	for j := 0; j < 4; j++ {
		box(502+j*10, 57-6*j, 6, 6+6*j, c)
	}
	text(557, 33, 1, white, fmt.Sprintf("%3d%%", d.battery))
	roundBox(636, 39, 48, 23, 4, white)
	box(640, 43, 40, 15, ink)
	box(685, 45, 4, 11, white)
	box(642, 45, max(1, min(36, d.battery*36/100)), 11, aqua)
	now := time.Now()
	label(0, 77, 720, 158, now.Format("15:04"), white, 5)
	months := []string{"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"}
	days := []string{"Воскресенье", "Понедельник", "Вторник", "Среда", "Четверг", "Пятница", "Суббота"}
	label(0, 236, 720, 44, fmt.Sprintf("%s, %d %s", days[now.Weekday()], now.Day(), months[now.Month()-1]), dim, 1)
}

func (d *desktopView) drawSheet() {
	c := apps[d.panel].color
	box(0, dockY, 720, 1280-dockY, ink)
	roundBox(20, 732, 680, 526, 38, card)
	under = card
	text(58, 756, 2, c, apps[d.panel].title)
	text(627, 762, 1, dim, "X")
	item := func(i int, k, v string) { y := 844 + i*72; text(60, y, 1, dim, k); text(325, y, 1, white, v) }
	button := func(x, y int, name string) {
		roundBox(x, y, 286, 94, 23, 0x203858)
		under = 0x203858
		label(x, y, 286, 94, name, white, 1)
		under = card
	}
	switch d.panel {
	case appMonitor:
		item(0, "ОЗУ", d.ram)
		item(1, "microSD", d.free)
		item(2, "Батарея", d.temp)
		item(3, "В работе", d.uptime)
	case appNetwork:
		link := "Отключено"
		if d.wifi {
			link = "Подключено"
		}
		item(0, "Wi-Fi", link)
		item(1, "IPv4", d.ip)
		ssh := "Выключен"
		if pid := num(read("/run/hikari-sshd.pid")); pid > 1 && syscall.Kill(pid, 0) == nil {
			ssh = "Порт 22"
		}
		item(2, "SSH", ssh)
		item(3, "Узел", read("/proc/sys/kernel/hostname"))
	case appTimer:
		t := int(elapsedWatch() / time.Second)
		label(36, 842, 648, 120, fmt.Sprintf("%02d:%02d:%02d", t/3600, t/60%60, t%60), white, 3)
		s := "Старт"
		if !watchStart.IsZero() {
			s = "Пауза"
		}
		button(60, 1020, s)
		button(374, 1020, "Сброс")
	case appSettings:
		item(0, "Яркость", fmt.Sprintf("%d %%", brightness*100/255))
		button(60, 887, "Темнее")
		button(374, 887, "Ярче")
		button(60, 1020, "Сон экрана")
		button(374, 1020, "Система")
	}
	label(42, 1158, 636, 78, "На рабочий стол", mint, 1)
	under = ink
	copy(d.sheet[:], frame[dockY*stride:])
}

func (d *desktopView) paint(a *auroraScene) {
	oldRot, oldLand, oldUnder := rotation, landscape, under
	rotation, landscape, under = 0, false, ink
	defer func() { rotation, landscape, under = oldRot, oldLand, oldUnder }()
	full, refresh := d.full, d.refresh
	d.full, d.refresh = false, false
	device := gpu
	gpu = nil
	if full {
		d.drawDock()
	}
	if refresh || full {
		d.header()
		if d.panel != 0 {
			d.drawSheet()
		}
	}
	gpu = device
	// Animate only the central 424 rows. Use the same A220 glyph batch as Aurora.
	box(0, 300, 720, dockY-300, ink)
	t := time.Since(a.start).Seconds()
	shades := [3]int{0x9763ff + int(35*math.Sin(t))<<16, 0x009bff + int(38*math.Sin(t*1.6))<<8, 0x3cfacd + int(45*math.Cos(t))<<16}
	if !a.cpu && gpu != nil {
		if err := a.palette(shades); err != nil {
			fmt.Println("desktop fallback", err)
			gpu.close()
			gpu = nil
			a.cpu = true
			rendererStatus()
		} else {
			a.submits++
		}
	}
	r := ribbons{a, t, shades}
	if a.cpu {
		// CPU text uses the shared font renderer. Keep it on the UI goroutine.
		saved := gpu
		gpu = nil
		r.desktopColumns(0, 43)
		gpu = saved
	} else {
		painters.split(0, 43, r.desktopColumns)
	}
	// Slide a cached panel up from the dock. Discard old pixels while closing.
	sliding := d.panel != 0 && d.slideCount >= 0
	moving := false
	if d.panel != 0 {
		u := min(1.0, time.Since(d.anim).Seconds()/slideDuration.Seconds())
		h := int((1 - math.Pow(1-u, 3)) * (1280 - dockY))
		if d.closing {
			h = 1280 - dockY - h
		}
		moving = h != d.visibleHeight || refresh || full
		if moving {
			copy(frame[dockY*stride:(1280-h)*stride], d.dock[:])
			copy(frame[(1280-h)*stride:], d.sheet[:h*stride])
			d.visibleHeight = h
		}
		if d.closing && u >= 1 {
			d.panel = 0
			d.closing = false
		}
	}
	if len(mem) == 0 {
		return
	}
	lo, hi := 300, dockY
	if refresh || full {
		lo = 0
	}
	if moving || full {
		hi = 1280
	}
	copyAnimatedRows(lo, hi)
	panDisplay()
	if sliding {
		d.slideCount++
		if time.Since(d.anim) >= slideDuration {
			d.slideFPS = float64(d.slideCount) / time.Since(d.anim).Seconds()
			d.slideCount = -1
		}
	}
	d.frames++
	a.totalFrames++
	if s := time.Since(d.measured).Seconds(); s >= 1 {
		d.fps = float64(d.frames) / s
		d.frames = 0
		d.measured = time.Now()
		mode := "GPU"
		if a.cpu {
			mode = "CPU"
		}
		str := fmt.Sprintf("%s %.2f FPS mean=%.2f frames=%d batches=%d panel=%d last_slide=%.2f\n", mode, d.fps, float64(a.totalFrames)/time.Since(a.first).Seconds(), a.totalFrames, a.submits, d.panel, d.slideFPS)
		os.WriteFile("/run/desktop.stats", []byte(str), 0644)
		d.sample()
	}
}

func (r ribbons) desktopColumns(first, end int) {
	a, t, shades := r.scene, r.t, r.shades
	for layer, color := range shades {
		for col := first; col < end; col++ {
			phase := float64(col)*.155 + t*.92 + float64(layer)*1.62
			mid := 498 + int(88*math.Sin(phase)+30*math.Cos(phase*1.8-1.45*t))
			for j := -2; j <= 2; j++ {
				z := int(8 - 3*math.Abs(float64(j)) + 1.8*math.Sin(3*phase+float64(j)+t*3))
				ch := symbols[min(8, max(0, z))]
				x, y := 16+col*16, mid+j*32
				if a.cpu {
					text(x, y, 1, color, string(ch))
					continue
				}
				glyph := &a.sheets[layer][ch-32]
				off := y*stride + x
				for k := 0; k < 512; k += 16 {
					copy(frame[off:off+16], glyph[k:k+16])
					off += stride
				}
			}
		}
	}
}
