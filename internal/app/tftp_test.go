package app

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestTftpService(t *testing.T) {
	c := core(t)
	ctx := context.Background()
	s := NewTftpService(c, NewFileService(c))
	s.emit = func(string, any) {}
	if x := s.State(ctx); x.On || x.Settings.Port != 69 || x.Settings.Allow != privateNets || x.Log == nil {
		t.Fatalf("%+v", x)
	}
	if s.Start(ctx, 69, privateNets, false) == nil {
		t.Fatal("started without a folder")
	}
	home, _ := os.UserHomeDir()
	for _, bad := range []string{home, filepath.Dir(home), string(filepath.Separator), filepath.Join(home, "no such folder")} {
		if s.choose(ctx, bad) == nil {
			t.Error("took", bad)
		}
	}
	dir := t.TempDir()
	if err := s.choose(ctx, dir); err != nil {
		t.Fatal(err)
	}
	p, err := net.ListenPacket("udp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	port := p.LocalAddr().(*net.UDPAddr).Port
	if err := s.Start(ctx, port, privateNets, true); err == nil || err.Error() != "the port is used by another program" {
		t.Error(err)
	}
	p.Close()
	if s.Start(ctx, port, "", true) == nil || s.Start(ctx, 0, privateNets, true) == nil {
		t.Error("bad settings")
	}
	if err := s.Start(ctx, port, "10.0.0.0/8", true); err != nil {
		t.Fatal(err)
	}
	if x := s.State(ctx); !x.On || !x.Settings.Write {
		t.Errorf("%+v", x)
	}
	if s.choose(ctx, dir) == nil || s.Start(ctx, port, privateNets, false) == nil {
		t.Error("changed while it runs")
	}
	s.Stop()
	s.Stop()
	// The folder is remembered, but not that files may be received.
	if x := NewTftpService(c, nil).State(ctx); x.On || x.Settings.Folder != dir || x.Settings.Allow != "10.0.0.0/8" || x.Settings.Write {
		t.Errorf("%+v", x)
	}
}
