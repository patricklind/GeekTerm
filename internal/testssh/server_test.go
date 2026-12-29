package testssh

import "testing"

func TestExitStatusBounds(t *testing.T) {
	for _, x := range []struct {
		arg  string
		want uint32
	}{
		{"0", 0},
		{"255", 255},
		{"4294967295", ^uint32(0)},
		{"-1", 0},
		{"4294967296", 0},
		{"not a number", 0},
	} {
		if got := exitStatus(x.arg); got != x.want {
			t.Errorf("exitStatus(%q) = %d, want %d", x.arg, got, x.want)
		}
	}
}
