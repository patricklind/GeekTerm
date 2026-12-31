package process

import (
	"bufio"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// What a program has started itself ends with it.
func TestChildrenEnd(t *testing.T) {
	cmd := exec.Command("powershell", "-NoProfile", "-Command", "$p = Start-Process ping -ArgumentList '-n','300','127.0.0.1' -PassThru -WindowStyle Hidden; [Console]::Out.WriteLine($p.Id); Start-Sleep 300")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	kill, err := Start(cmd, 0)
	if err != nil {
		t.Fatal(err)
	}
	line := make(chan string, 1)
	go func() { s, _ := bufio.NewReader(out).ReadString('\n'); line <- s }()
	var child int
	select {
	case s := <-line:
		child, err = strconv.Atoi(strings.TrimSpace(s))
	case <-time.After(time.Minute):
		kill()
		t.Fatal("the program did not run")
	}
	if err != nil {
		kill()
		t.Fatal(err)
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(child))
	if err != nil {
		kill()
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	kill()
	_ = cmd.Wait()
	if r, err := windows.WaitForSingleObject(h, 10_000); err != nil || r != windows.WAIT_OBJECT_0 {
		t.Errorf("the child still runs: %d %v", r, err)
	}
}
