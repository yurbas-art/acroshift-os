package main

import (
	"encoding/hex"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var lab = "no"
var cardCID, cardUUID string

func read(path string) string {
	data, _ := os.ReadFile(path)
	return strings.TrimSpace(string(data))
}

func keypad() int {
	for i := 0; i < 32; i++ {
		p := "/dual/sys/class/input/event" + strconv.Itoa(i)
		if read(p+"/device/name") != "keypad-pmic-fuji" {
			continue
		}
		dev := strings.Split(read(p+"/dev"), ":")
		if len(dev) != 2 || dev[0] != "13" {
			continue
		}
		minor, e := strconv.Atoi(dev[1])
		if e != nil || minor < 64 || minor > 95 {
			continue
		}
		if syscall.Mknod("/dual/key", syscall.S_IFCHR|0600, 13<<8|minor) != nil {
			return -1
		}
		fd, e := syscall.Open("/dual/key", syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
		syscall.Unlink("/dual/key")
		if e == nil {
			return fd
		}
	}
	return -1
}

func choose() bool {
	const flags = syscall.MS_RDONLY | syscall.MS_NOSUID | syscall.MS_NOEXEC | syscall.MS_NODEV
	if syscall.Mount("proc", "/dual/proc", "proc", flags, "") != nil {
		return false
	}
	cmd := read("/dual/proc/cmdline")
	if syscall.Unmount("/dual/proc", 0) != nil || cmd == "" {
		return false
	}
	for _, v := range []string{"charg", "recovery", "fota", "warmboot=1"} {
		if strings.Contains(strings.ToLower(cmd), v) {
			return false
		}
	}
	mock := ""
	if lab == "yes" {
		for _, arg := range strings.Fields(cmd) {
			if strings.HasPrefix(arg, "lab.key=") {
				mock = strings.TrimPrefix(arg, "lab.key=")
			}
		}
	}
	if mock == "" {
		if syscall.Mount("sysfs", "/dual/sys", "sysfs", flags, "") != nil {
			return false
		}
		defer syscall.Unmount("/dual/sys", 0)
	}
	fd := -1
	start := time.Now()
	var since time.Time
	for time.Since(start) < 3*time.Second {
		down := mock == "held" || mock == "brief" && time.Since(start) < 150*time.Millisecond
		if mock == "" {
			if fd < 0 {
				fd = keypad()
				if fd < 0 {
					time.Sleep(100 * time.Millisecond)
					continue
				}
				defer syscall.Close(fd)
			}
			var keys [16]byte
			// EVIOCGKEY(16), ARM EABI. KEY_VOLUMEUP = 115.
			_, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), 0x80104518, uintptr(unsafe.Pointer(&keys[0])))
			if e != 0 {
				return false
			}
			down = keys[115/8]&(1<<(115%8)) != 0
		}
		if !down {
			since = time.Time{}
		} else if since.IsZero() {
			since = time.Now()
		} else if time.Since(since) >= 300*time.Millisecond {
			return true
		}
		time.Sleep(25 * time.Millisecond)
	}
	return false
}

func ready() bool {
	for _, file := range []string{"init", "bin/busybox", "lib/ld-musl-armhf.so.1"} {
		info, e := os.Lstat("/dual/alpine/" + file)
		if e != nil || !info.Mode().IsRegular() || info.Mode()&0111 == 0 || info.Size() == 0 {
			return false
		}
	}
	sh, _ := os.Readlink("/dual/alpine/bin/sh")
	return sh == "/bin/busybox" && read("/dual/alpine/etc/alpine-release") != ""
}

const root = "/dual/alpine"

func loadModules() {
	for _, mod := range []string{"crc16", "mbcache", "jbd2", "ext4", "virtio_mmio", "virtio_blk"} {
		b, e := os.ReadFile("/" + mod + ".ko")
		if e != nil {
			panic(e)
		}
		_, _, err := syscall.Syscall(syscall.SYS_INIT_MODULE, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), uintptr(unsafe.Pointer(&[]byte{0}[0])))
		runtime.KeepAlive(b)
		if err != 0 {
			println(mod, err.Error())
		}
	}
}

// This card reports a false capacity. Only the tested 239 MiB partition
// after the first MiB may be used, even if a larger partition is present.
const (
	partitionSectors = "489472"
	firstSector      = "2048"
)

func mountCard() bool {
	if lab == "yes" {
		loadModules()
	}
	if syscall.Mount("sysfs", "/dual/sys", "sysfs", syscall.MS_RDONLY|syscall.MS_NODEV|syscall.MS_NOEXEC|syscall.MS_NOSUID, "") != nil {
		return false
	}
	defer syscall.Unmount("/dual/sys", 0)
	name := "mmcblk1p1"
	if lab == "yes" {
		name = "vda"
	}
	path := "/dual/sys/class/block/" + name
	for i := 0; i < 80 && read(path+"/size") == ""; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if read(path+"/size") != partitionSectors {
		return false
	}
	if lab != "yes" {
		base := "/dual/sys/class/block/mmcblk1"
		if read(path+"/start") != firstSector || read(base+"/device/type") != "SD" || len(cardCID) != 32 || read(base+"/device/cid") != cardCID {
			return false
		}
	}
	fields := strings.Split(read(path+"/dev"), ":")
	if len(fields) != 2 {
		return false
	}
	major, e := strconv.Atoi(fields[0])
	minor, e2 := strconv.Atoi(fields[1])
	if e != nil || e2 != nil || major < 1 || major > 4095 || minor < 0 || minor > 255 || lab != "yes" && major != 179 {
		return false
	}
	node := "/dev/" + name
	if syscall.Mknod(node, syscall.S_IFBLK|0600, major<<8|minor) != nil {
		return false
	}
	defer syscall.Unlink(node)
	f, e := os.Open(node)
	if e != nil {
		return false
	}
	var sb [128]byte
	_, e = f.ReadAt(sb[:], 1024)
	f.Close()
	if e != nil || sb[56] != 0x53 || sb[57] != 0xef || hex.EncodeToString(sb[104:120]) != cardUUID {
		return false
	}
	const flags = syscall.MS_NOATIME | syscall.MS_NODEV | syscall.MS_NOSUID
	if e = syscall.Mount(node, root, "ext4", flags|syscall.MS_RDONLY, "errors=remount-ro"); e != nil {
		println(e.Error())
		return false
	}
	if !ready() || read(root+"/etc/hikari-root") != "LT26w-SD-root-v1" || syscall.Mount(node, root, "ext4", flags|syscall.MS_REMOUNT, "errors=remount-ro") != nil {
		syscall.Unmount(root, 0)
		return false
	}
	return true
}

func sdRoot() bool {
	if !mountCard() {
		return false
	}
	if syscall.Chdir(root) != nil || syscall.Chroot(".") != nil {
		syscall.Chdir("/")
		syscall.Unmount(root, 0)
		return false
	}
	syscall.Chdir("/")
	return true
}

func main() {
	runtime.LockOSThread()
	if os.Getpid() != 1 {
		return
	}
	// Restore Sony's executable before any handoff, including ueventd.
	if err := syscall.Rename("/sony", "/init"); err != nil {
		syscall.Exec("/sony", []string{"/init"}, os.Environ())
		for {
			time.Sleep(time.Second)
		}
	}
	if choose() {
		println("Volume up held")
		if sdRoot() {
			syscall.Chdir("/")
			println("ALPINE HANDOFF")
		} else {
			syscall.Chdir("/")
			println("Alpine unavailable, fallback to Android")
		}
	}
	err := syscall.Exec("/init", []string{"/init"}, os.Environ())
	println("init exec failed", err.Error())
	for {
		time.Sleep(time.Second)
	}
}
