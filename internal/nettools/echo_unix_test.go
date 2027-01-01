//go:build darwin || linux

package nettools

import (
	"errors"
	"testing"

	"golang.org/x/sys/unix"
)

func TestAway(t *testing.T) {
	for _, x := range []struct {
		v4   bool
		err  error
		away bool
	}{{true, unix.EHOSTDOWN, true}, {true, unix.EHOSTUNREACH, true}, {true, unix.ENETUNREACH, false}, {false, unix.EHOSTDOWN, true}, {false, unix.EHOSTUNREACH, false}, {true, unix.EPERM, false}} {
		if away(x.v4, x.err) != x.away {
			t.Error(x)
		}
	}
	if !errors.Is(unsent(unix.EHOSTUNREACH), errNoWay) {
		t.Error("no way is not told")
	}
}
