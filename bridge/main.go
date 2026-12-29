package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	_ "embed"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/creack/pty"
	"golang.org/x/crypto/ssh"
)

//go:embed client.pub
var pub []byte

func check(e error) {
	if e != nil {
		log.Fatal(e)
	}
}

func main() {
	log.SetFlags(0)
	key, _, _, _, e := ssh.ParseAuthorizedKey(pub)
	check(e)
	_, private, e := ed25519.GenerateKey(rand.Reader)
	check(e)
	sign, e := ssh.NewSignerFromKey(private)
	check(e)
	cfg := &ssh.ServerConfig{MaxAuthTries: 3, PublicKeyCallback: func(m ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if m.User() == "sony" && bytes.Equal(k.Marshal(), key.Marshal()) {
			return nil, nil
		}
		return nil, fmt.Errorf("unauthorized")
	}}
	cfg.AddHostKey(sign)
	f, e := os.OpenFile("/dev/android_adb", os.O_RDWR, 0)
	check(e)
	defer f.Close()
	transport(f, cfg)
}

func serve(c net.Conn, cfg *ssh.ServerConfig) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(60 * time.Second))
	conn, chs, req, e := ssh.NewServerConn(c, cfg)
	if e != nil {
		return
	}
	defer conn.Close()
	c.SetDeadline(time.Time{})
	go ssh.DiscardRequests(req)
	for n := range chs {
		if n.ChannelType() != "session" {
			n.Reject(ssh.Prohibited, "session only")
			continue
		}
		ch, r, e := n.Accept()
		if e == nil {
			go session(ch, r)
		}
	}
}

func session(ch ssh.Channel, r <-chan *ssh.Request) {
	defer ch.Close()
	var size *pty.Winsize
	for q := range r {
		switch q.Type {
		case "pty-req":
			var p struct {
				Term       string
				W, H, X, Y uint32
				Modes      string
			}
			if ssh.Unmarshal(q.Payload, &p) != nil {
				q.Reply(false, nil)
				continue
			}
			size = &pty.Winsize{Rows: uint16(p.H), Cols: uint16(p.W)}
			q.Reply(true, nil)
		case "exec", "shell":
			args := []string{"ash"}
			if q.Type == "exec" {
				var v struct{ Cmd string }
				if ssh.Unmarshal(q.Payload, &v) != nil {
					q.Reply(false, nil)
					return
				}
				args = append(args, "-c", v.Cmd)
			} else {
				args = append(args, "-i")
			}
			cmd := exec.Command("/bin/busybox", args...)
			cmd.Dir = "/root"
			cmd.Env = []string{"PATH=/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "HOME=/root", "TERM=xterm-256color", "PS1=acroshift:\x5cw # ", "USER=root", "SHELL=/bin/ash"}
			q.Reply(true, nil)
			var err error
			if size != nil {
				f, e := pty.StartWithSize(cmd, size)
				if e != nil {
					fmt.Fprintln(ch, e)
					return
				}
				defer f.Close()
				go func() {
					for a := range r {
						var s struct{ W, H, X, Y uint32 }
						if a.Type == "window-change" && ssh.Unmarshal(a.Payload, &s) == nil {
							pty.Setsize(f, &pty.Winsize{Rows: uint16(s.H), Cols: uint16(s.W)})
						}
						a.Reply(false, nil)
					}
				}()
				go func() { io.Copy(f, ch); f.Close() }()
				io.Copy(ch, f)
				err = cmd.Wait()
			} else {
				go ssh.DiscardRequests(r)
				cmd.Stdout = ch
				cmd.Stderr = ch.Stderr()
				in, e := cmd.StdinPipe()
				if e != nil {
					return
				}
				go func() { io.Copy(in, ch); in.Close() }()
				err = cmd.Run()
			}
			var code uint32
			if err != nil {
				code = 1
				if cmd.ProcessState != nil {
					code = uint32(cmd.ProcessState.ExitCode())
				}
			}
			ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Code uint32 }{code}))
			return
		default:
			q.Reply(false, nil)
		}
	}
}

// Minimal single-service ADB transport. No shell, file transfer, or TCP proxy.
type stream struct {
	id, peer uint32
	p        net.Conn
	in       chan []byte
	ack      chan struct{}
	done     chan struct{}
}

func sum(b []byte) (s uint32) {
	for _, v := range b {
		s += uint32(v)
	}
	return
}

const maxPayload = 4096

// ADB v1 sends six little-endian words followed by the payload.
type adbHeader struct {
	Command, Arg0, Arg1     uint32
	Length, Checksum, Magic uint32
}

func readPacket(r io.Reader) (adbHeader, []byte, error) {
	var h adbHeader
	if err := binary.Read(r, binary.LittleEndian, &h); err != nil {
		return h, nil, err
	}
	if h.Command != ^h.Magic || h.Length > maxPayload {
		return h, nil, fmt.Errorf("invalid ADB header")
	}
	payload := make([]byte, h.Length)
	if _, err := io.ReadFull(r, payload); err != nil {
		return h, nil, err
	}
	if sum(payload) != h.Checksum {
		return h, nil, fmt.Errorf("ADB checksum mismatch")
	}
	return h, payload, nil
}

func transport(f io.ReadWriter, cfg *ssh.ServerConfig) {
	var mu sync.Mutex
	send := func(tag string, a, b uint32, data []byte) bool {
		mu.Lock()
		defer mu.Unlock()
		h := make([]byte, 24)
		copy(h, tag)
		le := binary.LittleEndian
		for i, v := range []uint32{a, b, uint32(len(data)), sum(data), ^le.Uint32(h)} {
			le.PutUint32(h[4+i*4:], v)
		}
		if _, e := f.Write(h); e != nil {
			return false
		}
		if len(data) > 0 {
			_, e := f.Write(data)
			return e == nil
		}
		return true
	}
	var active *stream
	stop := func() {
		if active != nil {
			close(active.done)
			active.p.Close()
			active = nil
		}
	}
	defer stop()
	var seq uint32
	online := false
	for {
		header, data, err := readPacket(f)
		if err != nil {
			return
		}
		var tag [4]byte
		binary.LittleEndian.PutUint32(tag[:], header.Command)
		a, b := header.Arg0, header.Arg1
		switch string(tag[:]) {
		case "CNXN":
			stop()
			online = send("CNXN", 0x01000000, maxPayload, []byte("device::ro.product.name=hikari;ro.product.model=AlpineLT26w;ro.product.device=hikari;features=;\x00"))
		case "OPEN":
			if !online || strings.TrimRight(string(data), "\x00") != "localabstract:alpine-ssh" || active != nil {
				send("CLSE", 0, a, nil)
				continue
			}
			seq++
			p, c := net.Pipe()
			s := &stream{seq, a, p, make(chan []byte, 1), make(chan struct{}, 1), make(chan struct{})}
			active = s
			if !send("OKAY", seq, a, nil) {
				return
			}
			go serve(c, cfg)
			go func() {
				for {
					select {
					case <-s.done:
						return
					case msg := <-s.in:
						if _, e := s.p.Write(msg); e != nil {
							return
						}
						if !send("OKAY", s.id, s.peer, nil) {
							return
						}
					}
				}
			}()
			go func() {
				buf := make([]byte, 4079)
				for {
					n, e := s.p.Read(buf)
					if e != nil {
						select {
						case <-s.done:
							return
						default:
							send("CLSE", s.id, s.peer, nil)
						}
						return
					}
					if !send("WRTE", s.id, s.peer, buf[:n]) {
						return
					}
					select {
					case <-s.ack:
					case <-s.done:
						return
					}
				}
			}()
		case "OKAY", "WRTE", "CLSE":
			if active == nil || active.peer != a || active.id != b {
				continue
			}
			switch string(tag[:]) {
			case "OKAY":
				select {
				case active.ack <- struct{}{}:
				default:
					return
				}
			case "WRTE":
				select {
				case active.in <- data:
				default:
					return
				}
			case "CLSE":
				stop()
				send("CLSE", b, a, nil)
			}
		}
	}
}
