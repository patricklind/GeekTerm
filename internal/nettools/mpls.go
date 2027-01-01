package nettools

import "encoding/binary"

// Label is one of those that routers put on a packet in an MPLS network, the
// outermost first.
type Label struct {
	Label int `json:"label"`
	Class int `json:"class"` // the traffic class, which was called EXP
	TTL   int `json:"ttl"`
}

// whole is how much of a packet there is before what is added to a message of
// an error, at the least (RFC 4884).
const whole = 128

// labelsAfter reads what a router has added after the start of the packet, which
// is long bytes. Older routers do not say how long it is, and then it is 128.
func labelsAfter(b []byte, long int) []Label {
	if long == 0 {
		long = whole
	}
	if long < whole || long > len(b) {
		return nil
	}
	return readLabels(b[long:])
}

// readLabels reads the labels (RFC 4950) among what was added. There can be
// other things, and without a checksum that fits it may be a part of the packet.
func readLabels(b []byte) (out []Label) {
	if len(b) < 8 || b[0]>>4 != 2 || checksum(b) != 0 {
		return nil
	}
	for b = b[4:]; len(b) >= 4; {
		n := int(binary.BigEndian.Uint16(b))
		if n < 4 || n > len(b) {
			return out
		}
		if b[2] == 1 && b[3] == 1 {
			for x := b[4:n]; len(x) >= 4 && len(out) < 16; x = x[4:] {
				v := binary.BigEndian.Uint32(x)
				out = append(out, Label{Label: int(v >> 12), Class: int(v >> 9 & 7), TTL: int(v & 255)})
				if v>>8&1 == 1 { // the innermost
					break
				}
			}
		}
		b = b[n:]
	}
	return out
}
