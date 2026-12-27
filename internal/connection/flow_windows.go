package connection

import (
	"unsafe"

	"go.bug.st/serial"
	"golang.org/x/sys/windows"
)

// The parts of a DCB that x/sys gives no names, from winbase.h.
const (
	outCTS  = 1 << 2
	outX    = 1 << 8
	inX     = 1 << 9
	rtsMask = 3 << 12
	rtsOn   = 1 << 12
	rtsFlow = 2 << 12
)

func setFlow(p serial.Port, _ *serial.Mode, flow string) error {
	h, err := portHandle(p)
	if err != nil {
		return err
	}
	d := windows.DCB{}
	d.DCBlength = uint32(unsafe.Sizeof(d))
	if err := windows.GetCommState(windows.Handle(h), &d); err != nil {
		return err
	}
	d.Flags = flowFlags(d.Flags, flow)
	d.XonChar, d.XoffChar = 0x11, 0x13
	return windows.SetCommState(windows.Handle(h), &d)
}

func flowFlags(f uint32, flow string) uint32 {
	f = f&^(outCTS|outX|inX|rtsMask) | rtsOn
	switch flow {
	case FlowHardware:
		f = f&^rtsMask | outCTS | rtsFlow
	case FlowSoftware:
		f |= outX | inX
	}
	return f
}
