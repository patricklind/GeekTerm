package connection

import (
	"strings"
	"testing"
)

func TestSerialSettings(t *testing.T) {
	if s := (Serial{}).String(); s != "9600 8N1" {
		t.Error(s)
	}
	if s := (Serial{Baud: 115200, DataBits: 7, Parity: "even", StopBits: "2"}).String(); s != "115200 7E2" {
		t.Error(s)
	}
	if s := (Serial{Flow: FlowHardware}).String(); s != "9600 8N1 RTS/CTS" {
		t.Error(s)
	}
	for _, p := range []string{"COM3", "/dev/cu.usbserial-1410", "/dev/ttyUSB0", "/dev/serial/by-id/usb-FTDI_1:2-if00"} {
		if err := CheckSerial(p, Serial{}); err != nil {
			t.Error(p, err)
		}
	}
	for _, p := range []string{"", "COM0", "com3", "/etc/passwd", "/dev/../etc/passwd", "/dev/a b", "/dev/", "-x"} {
		if CheckSerial(p, Serial{}) == nil {
			t.Error("accepted", p)
		}
	}
	for _, s := range []Serial{{Baud: 1}, {DataBits: 9}, {Parity: "x"}, {StopBits: "3"}, {Flow: "x"}} {
		if CheckSerial("COM1", s) == nil {
			t.Error("accepted", s)
		}
	}
	d := &Dialer{UI: &ui{}}
	if _, err := d.Serial("/dev/cu.geekterm-none", Serial{}); err == nil || !strings.HasPrefix(err.Error(), "connect to /dev/cu.geekterm-none: ") {
		t.Error(err)
	}
	if _, err := SerialPorts(); err != nil {
		t.Error(err)
	}
}
