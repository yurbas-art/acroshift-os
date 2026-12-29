package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/creack/pty"
	vt "github.com/hinshun/vt10x"
)

func check(e error) {
	if e != nil {
		panic(e)
	}
}

func read(path string) string {
	data, _ := os.ReadFile(path)
	return strings.TrimSpace(string(data))
}

func num(s string) int {
	value, _ := strconv.Atoi(s)
	return value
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
	ioctl(0x4600, uintptr(unsafe.Pointer(&screenInfo[0])))
	fmt.Println("fb", screenInfo[:20])
	if screenInfo[0] != 720 || screenInfo[1] != 1280 || screenInfo[6] != 32 || screenInfo[9] != 8 || screenInfo[12] != 8 || screenInfo[15] != 8 {
		panic("unexpected mode")
	}
	mem, e = syscall.Mmap(fd, 0, stride*1280*4, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	check(e)
	screenInfo[4] = 0
	screenInfo[5] = 0
	screenInfo[21] = 0
	ioctl(0x4611, 0)
	check(os.WriteFile("/tmp/lcd.pid", []byte(strconv.Itoa(os.Getpid())), 0600))
	defer os.Remove("/tmp/lcd.pid")
	refreshRenderer()
	defer func() {
		if gpu != nil {
			gpu.close()
		}
	}()
	painters = newRenderTeam(runtime.GOMAXPROCS(0))
	defer painters.close()
	run()
}

var term vt.Terminal
var master *os.File
var custom string
var on = true

const screenTimeout = 3 * time.Minute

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
			handleInput(p, &origin)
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
			if desk != nil && on && time.Since(active) > screenTimeout {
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
			if on && time.Since(active) > screenTimeout {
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
