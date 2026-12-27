package connection

import "testing"

func TestFlowFlags(t *testing.T) {
	const other = 1 | 1<<4 // fBinary and DTR
	for flow, want := range map[string]uint32{"": other | 1<<12, "none": other | 1<<12, FlowHardware: other | 1<<2 | 2<<12, FlowSoftware: other | 1<<8 | 1<<9 | 1<<12} {
		for _, before := range []uint32{other, other | outCTS | outX | inX | rtsMask} {
			if f := flowFlags(before, flow); f != want {
				t.Errorf("%s: %x", flow, f)
			}
		}
	}
	if _, err := portHandle(nil); err == nil {
		t.Error("no port")
	}
}
