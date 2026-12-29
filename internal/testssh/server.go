// Package testssh is an in-process SSH server for tests. It simulates a
// device; it is not evidence of compatibility with real hardware.
package testssh

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

type Server struct {
	Addr string
	Host string
	Port int
	Key  ssh.Signer
	ln   net.Listener
}

type Options struct {
	Key         ssh.Signer        // host key; generated when nil
	Password    string            // password method
	Interactive map[string]string // prompt -> expected answer
	Authorized  ssh.PublicKey
	Listen      string
	Mute        bool // accept the login, then never answer
	Config      func(*ssh.ServerConfig)
	Files       string                                     // folder that SFTP starts in; no SFTP when empty
	Program     string                                     // an SFTP server to run instead of the built-in one
	Exec        func(command string, c ssh.Channel) uint32 // returns the exit status
	Silent      bool                                       // accept SFTP, then never answer
	Stuck       bool                                       // start SFTP properly, then never answer
}

func NewKey(t testing.TB) ssh.Signer {
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func Start(t testing.TB, o Options) *Server {
	t.Helper()
	if o.Key == nil {
		o.Key = NewKey(t)
	}
	cfg := &ssh.ServerConfig{MaxAuthTries: 6}
	if o.Password != "" {
		cfg.PasswordCallback = func(_ ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			if string(p) == o.Password {
				return nil, nil
			}
			return nil, fmt.Errorf("denied")
		}
	}
	if o.Interactive != nil {
		cfg.KeyboardInteractiveCallback = func(_ ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			for _, q := range []string{"Password: ", "Verification code: "} {
				want, ok := o.Interactive[q]
				if !ok {
					continue
				}
				a, err := ask("", "", []string{q}, []bool{false})
				if err != nil || len(a) != 1 || a[0] != want {
					return nil, fmt.Errorf("denied")
				}
			}
			return nil, nil
		}
	}
	if o.Authorized != nil {
		cfg.PublicKeyCallback = func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if bytes.Equal(k.Marshal(), o.Authorized.Marshal()) {
				return nil, nil
			}
			return nil, fmt.Errorf("denied")
		}
	}
	if o.Config != nil {
		o.Config(cfg)
	}
	cfg.AddHostKey(o.Key)
	if o.Listen == "" {
		o.Listen = "127.0.0.1:0"
	}
	ln, err := net.Listen("tcp", o.Listen)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	a := ln.Addr().(*net.TCPAddr)
	s := &Server{Addr: a.String(), Host: a.IP.String(), Port: a.Port, Key: o.Key, ln: ln}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go serve(c, cfg, o)
		}
	}()
	return s
}

func (s *Server) Stop() { s.ln.Close() }

func serve(nc net.Conn, cfg *ssh.ServerConfig, o Options) {
	defer nc.Close()
	nc.SetDeadline(time.Now().Add(time.Minute))
	conn, chans, reqs, err := ssh.NewServerConn(nc, cfg)
	if err != nil {
		return
	}
	nc.SetDeadline(time.Time{})
	defer conn.Close()
	go forwards(conn, reqs)
	for ch := range chans {
		if o.Mute {
			continue
		}
		switch ch.ChannelType() {
		case "session":
			c, r, err := ch.Accept()
			if err == nil {
				go shell(c, r, o)
			}
		case "direct-tcpip":
			var m struct {
				Host  string
				Port  uint32
				OHost string
				OPort uint32
			}
			ssh.Unmarshal(ch.ExtraData(), &m)
			out, err := net.Dial("tcp", net.JoinHostPort(m.Host, strconv.Itoa(int(m.Port))))
			if err != nil {
				ch.Reject(ssh.ConnectionFailed, err.Error())
				continue
			}
			c, r, err := ch.Accept()
			if err != nil {
				out.Close()
				continue
			}
			go ssh.DiscardRequests(r)
			go func() { io.Copy(c, out); c.Close() }()
			go func() { io.Copy(out, c); out.Close() }()
		default:
			ch.Reject(ssh.UnknownChannelType, "")
		}
	}
}

// forwards implements remote forwarding.
func forwards(conn *ssh.ServerConn, reqs <-chan *ssh.Request) {
	for r := range reqs {
		var m struct {
			Host string
			Port uint32
		}
		if r.Type != "tcpip-forward" || ssh.Unmarshal(r.Payload, &m) != nil {
			r.Reply(false, nil)
			continue
		}
		ln, err := net.Listen("tcp", net.JoinHostPort(m.Host, strconv.Itoa(int(m.Port))))
		if err != nil {
			r.Reply(false, nil)
			continue
		}
		r.Reply(true, nil)
		go func() { conn.Wait(); ln.Close() }()
		go func() {
			for {
				in, err := ln.Accept()
				if err != nil {
					return
				}
				c, cr, err := conn.OpenChannel("forwarded-tcpip", ssh.Marshal(struct {
					Host  string
					Port  uint32
					OHost string
					OPort uint32
				}{m.Host, m.Port, "127.0.0.1", 1}))
				if err != nil {
					in.Close()
					continue
				}
				go ssh.DiscardRequests(cr)
				go func() { io.Copy(c, in); c.Close() }()
				go func() { io.Copy(in, c); in.Close() }()
			}
		}()
	}
}

// shell understands: size, flood <bytes>, exit <code>, and hangup, which
// closes without a status; everything else echoes.
func exitStatus(arg string) uint32 {
	n, err := strconv.ParseUint(arg, 10, 64)
	if err != nil || n > 1<<32-1 {
		return 0
	}
	return uint32(n)
}

func shell(c ssh.Channel, reqs <-chan *ssh.Request, o Options) {
	defer c.Close()
	size := make(chan [2]uint32, 16)
	started := make(chan struct{})
	go func() {
		for r := range reqs {
			switch r.Type {
			case "pty-req":
				n := binary.BigEndian.Uint32(r.Payload)
				size <- [2]uint32{binary.BigEndian.Uint32(r.Payload[4+n:]), binary.BigEndian.Uint32(r.Payload[8+n:])}
			case "window-change":
				size <- [2]uint32{binary.BigEndian.Uint32(r.Payload), binary.BigEndian.Uint32(r.Payload[4:])}
			case "shell":
				close(started)
			case "subsystem":
				r.Reply(o.Files != "" || o.Silent || o.Stuck, nil)
				if o.Stuck {
					c.Write([]byte{0, 0, 0, 5, 2, 0, 0, 0, 3}) // SSH_FXP_VERSION 3
					continue
				}
				if o.Program != "" {
					cmd := exec.Command(o.Program, "-d", o.Files)
					cmd.Stdin, cmd.Stdout = c, c
					cmd.Run()
					c.Close()
					return
				}
				if o.Files != "" && !o.Silent {
					if s, err := sftp.NewServer(c, sftp.WithServerWorkingDirectory(o.Files)); err == nil {
						s.Serve()
					}
					c.Close()
					return
				}
				continue
			case "exec":
				r.Reply(true, nil)
				if o.Exec != nil {
					code := o.Exec(string(r.Payload[4:]), c)
					c.CloseWrite()
					c.SendRequest("exit-status", false, binary.BigEndian.AppendUint32(nil, code))
					c.Close()
					return
				}
				fmt.Fprintf(c, "ran %s\r\n", r.Payload[4:])
				c.SendRequest("exit-status", false, []byte{0, 0, 0, 0})
				c.Close()
				return
			}
			if r.WantReply {
				r.Reply(true, nil)
			}
		}
	}()
	<-started
	fmt.Fprint(c, "sim# ")
	var cur [2]uint32
	var line []byte
	b := make([]byte, 4096)
	for {
		n, err := c.Read(b)
		if err != nil {
			return
		}
		for _, x := range b[:n] {
			if x != '\r' {
				line = append(line, x)
				continue
			}
			cmd, arg, _ := strings.Cut(string(line), " ")
			line = nil
			num, _ := strconv.Atoi(arg)
			switch cmd {
			case "hangup":
				return
			case "size":
				for len(size) > 0 {
					cur = <-size
				}
				fmt.Fprintf(c, "%dx%d\r\n", cur[0], cur[1])
			case "flood":
				chunk := bytes.Repeat([]byte("x"), 32<<10)
				for num > 0 {
					k := min(num, len(chunk))
					if _, err := c.Write(chunk[:k]); err != nil {
						return
					}
					num -= k
				}
				fmt.Fprint(c, "\r\ndone\r\n")
			case "exit":
				// OpenSSH ends the output before it reports the status.
				c.CloseWrite()
				time.Sleep(20 * time.Millisecond)
				c.SendRequest("exit-status", false, binary.BigEndian.AppendUint32(nil, exitStatus(arg)))
				return
			default:
				fmt.Fprintf(c, "%s %s\r\n", cmd, arg)
			}
			fmt.Fprint(c, "sim# ")
		}
	}
}
