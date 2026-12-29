package terminal

import (
	"reflect"
	"strings"
	"testing"
)

func TestOutputObserverHandlesChunksAndTerminalControls(t *testing.T) {
	var got []string
	o := newOutputObserver(func(line string) { got = append(got, line) })
	if lines := o.accept([]byte("%LINK-3-UP")); len(lines) != 0 {
		t.Fatal(lines)
	}
	lines := o.accept([]byte("\x1b[31mDOWN\x1b[0m: Interface Gi1/0/1, changed state to down\r\nnext line\n"))
	o.deliverLines(lines)
	if want := []string{"%LINK-3-UPDOWN: Interface Gi1/0/1, changed state to down", "next line"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestOutputObserverBackspaceRemovesWholeUTF8Characters(t *testing.T) {
	o := newOutputObserver(func(string) {})
	lines := o.accept([]byte("føx\b😀z\b\r"))
	if want := []string{"fø😀"}; !reflect.DeepEqual(lines, want) {
		t.Fatalf("got %#v, want %#v", lines, want)
	}
}

func TestOutputObserverPauseClearAndDisableDiscardPartialLines(t *testing.T) {
	var got []string
	o := newOutputObserver(func(line string) { got = append(got, line) })
	o.accept([]byte("partial"))
	o.pause(true)
	if lines := o.accept([]byte("ignored\n")); len(lines) != 0 {
		t.Fatal(lines)
	}
	o.pause(false)
	o.clearPending()
	lines := o.accept([]byte("fresh\n"))
	o.deliverLines(lines)
	if !reflect.DeepEqual(got, []string{"fresh"}) {
		t.Fatal(got)
	}
	o.stop()
	lines = o.accept([]byte("after disable\n"))
	o.deliverLines(lines)
	if !reflect.DeepEqual(got, []string{"fresh"}) {
		t.Fatal(got)
	}
}

func TestOutputObserverBoundsAnUnterminatedLine(t *testing.T) {
	o := newOutputObserver(func(string) {})
	if lines := o.accept([]byte(strings.Repeat("a", maxObservedLine+4) + "\n")); len(lines) != 0 {
		t.Fatal("oversized line was retained")
	}
	if lines := o.accept([]byte("ok\n")); len(lines) != 1 || lines[0] != "ok" {
		t.Fatal(lines)
	}
}

func TestDisableCLIAnalysisStopsEveryTerminalObserver(t *testing.T) {
	var got []string
	o := newOutputObserver(func(line string) { got = append(got, line) })
	o.accept([]byte("pending"))
	terminal := &term{observe: o}
	e := &Engine{live: map[*term]chan struct{}{terminal: nil}}
	e.DisableCLIAnalysis()
	if terminal.observe != nil {
		t.Fatal("terminal still has a live observer")
	}
	lines := o.accept([]byte(" secret=never-deliver\n"))
	o.deliverLines(lines)
	if len(got) != 0 {
		t.Fatalf("observer delivered after disable: %#v", got)
	}
}

func TestOutputObserverExpiresPartialLine(t *testing.T) {
	o := newOutputObserver(func(string) {})
	defer o.stop()
	o.accept([]byte("partial secret-like value"))
	o.mu.Lock()
	generation := o.generation
	o.mu.Unlock()
	o.expirePending(generation)
	if lines := o.accept([]byte("continued\n")); !reflect.DeepEqual(lines, []string{"continued"}) {
		t.Fatalf("got %#v after expiring the partial line", lines)
	}
}

func TestCLIAnalysisIsPerTerminalAndActionsStopDelivery(t *testing.T) {
	e := &Engine{live: map[*term]chan struct{}{}}
	first, second := &term{id: "first"}, &term{id: "second"}
	e.live[first], e.live[second] = make(chan struct{}), make(chan struct{})
	var got []string
	if err := e.SetCLIAnalysis("first", "enable", func(line string) { got = append(got, line) }); err != nil {
		t.Fatal(err)
	}
	if second.observe != nil {
		t.Fatal("analysis was inherited by another terminal")
	}
	lines := first.observe.accept([]byte("matched line\n"))
	first.observe.deliverLines(lines)
	if !reflect.DeepEqual(got, []string{"matched line"}) {
		t.Fatal(got)
	}
	if err := e.SetCLIAnalysis("first", "pause", nil); err != nil {
		t.Fatal(err)
	}
	if lines := first.observe.accept([]byte("paused line\n")); len(lines) != 0 {
		t.Fatal(lines)
	}
	if err := e.SetCLIAnalysis("first", "disable", nil); err != nil {
		t.Fatal(err)
	}
	if first.observe != nil {
		t.Fatal("disabled observer remained attached")
	}
	if err := e.SetCLIAnalysis("second", "resume", nil); err == nil {
		t.Fatal("resume enabled analysis that was off")
	}
}
