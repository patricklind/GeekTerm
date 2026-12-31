package app

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/geekterm/geekterm/internal/tftp"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// tftpIdle is how long the server may stand unused before it stops.
const tftpIdle = time.Hour

// privateNets is where equipment usually is.
const privateNets = "10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16"

// TftpService runs the TFTP server. It never starts by itself.
type TftpService struct {
	c    *Core
	f    *FileService
	emit func(name string, v any)

	mu   sync.Mutex
	srv  *tftp.Server
	set  TftpSettings
	read bool // set has been read
	log  []tftp.Event
}

// TftpSettings are remembered. That files may be received is not.
type TftpSettings struct {
	Folder string `json:"folder"`
	Port   int    `json:"port"`
	Allow  string `json:"allow"`
	Write  bool   `json:"write"`
}

type TftpState struct {
	On        bool         `json:"on"`
	Settings  TftpSettings `json:"settings"`
	Addresses []string     `json:"addresses"` // of this computer
	Log       []tftp.Event `json:"log"`       // the latest last
}

func NewTftpService(c *Core, f *FileService) *TftpService {
	s := &TftpService{c: c, f: f, emit: func(name string, v any) {
		if a := application.Get(); a != nil {
			a.Event.Emit(name, v)
		}
	}}
	c.part("tftp", s.busy, s.Stop)
	return s
}

// busy tells whether a file is on its way.
func (s *TftpService) busy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.srv != nil && slices.ContainsFunc(s.log, func(e tftp.Event) bool { return e.State == "running" })
}

// load reads what was used last. The caller holds mu.
func (s *TftpService) load(ctx context.Context) {
	if s.read {
		return
	}
	s.read, s.set = true, TftpSettings{Port: 69, Allow: privateNets}
	if v, err := s.c.DB.Setting(ctx, "tftp"); err == nil && v != "" {
		_ = json.Unmarshal([]byte(v), &s.set)
	}
	s.set.Write = false
}

func (s *TftpService) State(ctx context.Context) TftpState {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load(ctx)
	return TftpState{On: s.srv != nil, Settings: s.set, Addresses: addresses(), Log: append([]tftp.Event{}, s.log...)}
}

// addresses are what equipment can use to reach this computer.
func addresses() []string {
	out := []string{}
	list, _ := net.Interfaces()
	for _, i := range list {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		all, _ := i.Addrs()
		for _, a := range all {
			if n, ok := a.(*net.IPNet); ok && n.IP.IsGlobalUnicast() && n.IP.To4() != nil {
				out = append(out, n.IP.String())
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Folder asks which folder to show. It returns the one in use when cancelled.
func (s *TftpService) Folder(ctx context.Context) (string, error) {
	s.mu.Lock()
	s.load(ctx)
	now := s.set.Folder
	s.mu.Unlock()
	at := now
	p, err := dialogFor(ctx, application.Get().Dialog.OpenFile().CanChooseDirectories(true).CanChooseFiles(false).CanCreateDirectories(true).SetDirectory(s.f.start(&at, "Documents"))).PromptForSingleSelection()
	if err != nil || p == "" {
		return now, err
	}
	return p, s.choose(ctx, p)
}

func (s *TftpService) choose(ctx context.Context, p string) error {
	if err := checkShared(p); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load(ctx)
	if s.srv != nil {
		return errors.New("stop the server first")
	}
	s.set.Folder = p
	return s.save(ctx)
}

func (s *TftpService) save(ctx context.Context) error {
	x := s.set
	x.Write = false
	b, _ := json.Marshal(x)
	return s.c.DB.SetSetting(ctx, "tftp", string(b))
}

// checkShared refuses folders that hold much more than files for equipment.
func checkShared(p string) error {
	i, err := os.Stat(p)
	if err != nil {
		return err
	}
	bad := !i.IsDir() || filepath.Dir(filepath.Clean(p)) == filepath.Clean(p)
	if home, err := os.UserHomeDir(); err == nil {
		// Neither the home folder nor one that it is in.
		for h := home; !bad; h = filepath.Dir(h) {
			if j, err := os.Stat(h); err == nil && os.SameFile(i, j) {
				bad = true
			}
			if filepath.Dir(h) == h {
				break
			}
		}
	}
	if bad {
		return errors.New("choose a folder of its own for the server; everyone who can reach it can read the files")
	}
	return nil
}

// Start opens the server on the folder that was chosen.
func (s *TftpService) Start(ctx context.Context, port int, allow string, write bool) error {
	if port < 1 || port > 65535 {
		return errors.New("port must be between 1 and 65535")
	}
	nets, err := tftp.Networks(allow)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.c.on("tftp"); err != nil { // Stop waits for the same lock
		return err
	}
	s.load(ctx)
	if s.srv != nil {
		return errors.New("the server is running already")
	}
	if s.set.Folder == "" {
		return errors.New("choose a folder first")
	}
	if err := checkShared(s.set.Folder); err != nil {
		return err
	}
	srv, err := tftp.Start(tftp.Options{Addr: ":" + strconv.Itoa(port), Dir: s.set.Folder, Write: write, Allow: nets, Emit: s.happened})
	if err != nil {
		return err
	}
	s.srv, s.set.Port, s.set.Allow, s.set.Write, s.log = srv, port, allow, write, nil
	if err := s.save(ctx); err != nil {
		s.srv = nil
		go srv.Close()
		return err
	}
	s.c.Engine.Audit("tftp.started", s.set.Folder)
	go s.watch(srv)
	go s.emit("tftp-state", true)
	return nil
}

// watch stops the server when it has been forgotten.
func (s *TftpService) watch(srv *tftp.Server) {
	for range time.Tick(time.Minute) {
		s.mu.Lock()
		mine := s.srv == srv
		s.mu.Unlock()
		if !mine {
			return
		}
		if srv.Idle() > tftpIdle {
			s.Stop()
			return
		}
	}
}

func (s *TftpService) happened(e tftp.Event) {
	s.mu.Lock()
	if i := slices.IndexFunc(s.log, func(x tftp.Event) bool { return x.ID == e.ID }); i >= 0 {
		s.log[i] = e
	} else if s.log = append(s.log, e); len(s.log) > 200 {
		s.log = slices.Delete(s.log, 0, len(s.log)-200)
	}
	s.mu.Unlock()
	if e.State != "running" {
		s.c.Engine.Audit("tftp."+e.State, e.Peer+" "+e.Name)
	}
	s.emit("tftp", e)
}

func (s *TftpService) Stop() {
	s.mu.Lock()
	srv := s.srv
	s.srv = nil
	s.set.Write = false
	s.mu.Unlock()
	if srv != nil {
		srv.Close() // waits for the transfers, which tell how they ended
		s.c.Engine.Audit("tftp.stopped", "")
		s.emit("tftp-state", false)
	}
}
