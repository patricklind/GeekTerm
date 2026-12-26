package connection

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.bug.st/serial"
)

// Serial is how a serial line is set up. Zero values mean 9600 8N1, which is
// what most network equipment uses.
type Serial struct {
	Baud     int    `json:"baud,omitempty"`
	DataBits int    `json:"dataBits,omitempty"`
	Parity   string `json:"parity,omitempty"`   // none, odd, even, mark, space
	StopBits string `json:"stopBits,omitempty"` // 1, 1.5, 2
}

var (
	parities = map[string]serial.Parity{"": serial.NoParity, "none": serial.NoParity, "odd": serial.OddParity, "even": serial.EvenParity, "mark": serial.MarkParity, "space": serial.SpaceParity}
	stopBits = map[string]serial.StopBits{"": serial.OneStopBit, "1": serial.OneStopBit, "1.5": serial.OnePointFiveStopBits, "2": serial.TwoStopBits}
	// Both kinds are accepted everywhere, so a database can move between systems.
	device = regexp.MustCompile(`^(COM[1-9]\d{0,3}|/dev/[A-Za-z0-9._+:/-]{1,200})$`)
)

func (s Serial) mode() (*serial.Mode, error) {
	m := &serial.Mode{BaudRate: s.Baud, DataBits: s.DataBits}
	if m.BaudRate == 0 {
		m.BaudRate = 9600
	}
	if m.DataBits == 0 {
		m.DataBits = 8
	}
	var okP, okS bool
	m.Parity, okP = parities[s.Parity]
	m.StopBits, okS = stopBits[s.StopBits]
	if m.BaudRate < 50 || m.BaudRate > 4_000_000 || m.DataBits < 5 || m.DataBits > 8 || !okP || !okS {
		return nil, errors.New("invalid serial line settings")
	}
	return m, nil
}

func (s Serial) String() string {
	m, err := s.mode()
	if err != nil {
		return "?"
	}
	stop := s.StopBits
	if stop == "" {
		stop = "1"
	}
	p := "N"
	if s.Parity != "" {
		p = strings.ToUpper(s.Parity[:1])
	}
	return strconv.Itoa(m.BaudRate) + " " + strconv.Itoa(m.DataBits) + p + stop
}

// CheckSerial validates a port name and its settings.
func CheckSerial(port string, s Serial) error {
	if !device.MatchString(port) || strings.Contains(port, "..") {
		return errors.New("invalid serial port (use a name such as COM3 or /dev/cu.usbserial-1)")
	}
	_, err := s.mode()
	return err
}

// SerialPorts lists the ports that are present.
func SerialPorts() ([]string, error) {
	list, err := serial.GetPortsList()
	if err != nil {
		return nil, fmt.Errorf("serial ports: %w", err)
	}
	if runtime.GOOS == "darwin" {
		// Every device is there twice. Opening tty.* waits for a modem.
		list = slices.DeleteFunc(list, func(p string) bool { return strings.HasPrefix(p, "/dev/tty.") })
	}
	slices.Sort(list)
	return append([]string{}, list...), nil
}

// Serial opens a serial port.
func (d *Dialer) Serial(port string, s Serial) (Conn, error) {
	if err := CheckSerial(port, s); err != nil {
		return nil, err
	}
	m, _ := s.mode()
	d.UI.Notice("Connecting to " + port + " (" + s.String() + ")")
	p, err := serial.Open(port, m)
	if err != nil {
		var pe *serial.PortError
		if errors.As(err, &pe) {
			switch pe.Code() {
			case serial.PortBusy:
				err = errors.New("the port is used by another program")
			case serial.PortNotFound:
				err = errors.New("the port was not found; is the cable connected?")
			case serial.PermissionDenied:
				err = errors.New("you do not have permission to use the port")
			case serial.InvalidSpeed, serial.InvalidDataBits, serial.InvalidParity, serial.InvalidStopBits:
				err = errors.New("this computer does not support these line settings")
			}
		}
		return nil, fmt.Errorf("connect to %s: %w", port, err)
	}
	d.audit("serial.connected", port)
	return &serialConn{p: p}, nil
}

type serialConn struct {
	p      serial.Port
	mu     sync.Mutex // keeps Break from touching a closed port
	closed bool
}

func (c *serialConn) Read(p []byte) (int, error) { return c.p.Read(p) }

func (c *serialConn) Write(p []byte) (int, error) {
	for sent := 0; sent < len(p); {
		n, err := c.p.Write(p[sent:])
		if err != nil {
			return sent + n, err
		}
		if n == 0 {
			return sent, io.ErrShortWrite
		}
		sent += n
	}
	return len(p), nil
}

func (c *serialConn) Resize(int, int) error { return nil } // a serial line has no size

// Wait is reached only when reading failed: a serial line never ends by itself.
func (c *serialConn) Wait() string { return "the serial port was disconnected" }

func (c *serialConn) Break() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errors.New("the serial port was disconnected")
	}
	return c.p.Break(500 * time.Millisecond)
}

func (c *serialConn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	return c.p.Close()
}
