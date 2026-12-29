package resolved

import (
	"encoding/binary"
	"errors"
)

// encoder writes little-endian D-Bus values; offsets count from the start
// of buf, which callers keep 8-aligned within the message.
type encoder struct{ buf []byte }

func (e *encoder) align(n int) {
	for len(e.buf)%n != 0 {
		e.buf = append(e.buf, 0)
	}
}

func (e *encoder) byte(b byte) { e.buf = append(e.buf, b) }

func (e *encoder) u32(v uint32) {
	e.align(4)
	e.buf = binary.LittleEndian.AppendUint32(e.buf, v)
}

func (e *encoder) i32(v int32) { e.u32(uint32(v)) }

func (e *encoder) bool(v bool) {
	if v {
		e.u32(1)
		return
	}
	e.u32(0)
}

func (e *encoder) string(s string) {
	e.u32(uint32(len(s)))
	e.buf = append(e.buf, s...)
	e.buf = append(e.buf, 0)
}

func (e *encoder) signature(s string) {
	e.buf = append(e.buf, byte(len(s)))
	e.buf = append(e.buf, s...)
	e.buf = append(e.buf, 0)
}

// array writes an array whose elements align to elementAlign; the length
// counts the element bytes only, not the padding before the first one.
func (e *encoder) array(elementAlign int, elements func()) {
	e.u32(0)
	at := len(e.buf) - 4
	e.align(elementAlign)
	start := len(e.buf)
	elements()
	binary.LittleEndian.PutUint32(e.buf[at:], uint32(len(e.buf)-start))
}

// decoder reads the header field array of a message; base is the offset of
// buf within the message, for alignment.
type decoder struct {
	buf   []byte
	pos   int
	base  int
	order binary.ByteOrder
	err   error
}

var errShort = errors.New("short D-Bus header")

func (d *decoder) more() bool { return d.err == nil && d.pos < len(d.buf) }

func (d *decoder) align(n int) {
	for (d.base+d.pos)%n != 0 && d.pos < len(d.buf) {
		d.pos++
	}
}

func (d *decoder) take(n int) []byte {
	if d.err != nil || d.pos+n > len(d.buf) {
		d.err = errShort
		return make([]byte, n)
	}
	out := d.buf[d.pos : d.pos+n]
	d.pos += n
	return out
}

func (d *decoder) byte() byte { return d.take(1)[0] }

func (d *decoder) u32() uint32 {
	d.align(4)
	return d.order.Uint32(d.take(4))
}

func (d *decoder) string() string {
	n := d.u32()
	if uint64(n) > uint64(len(d.buf)) {
		d.err = errShort
		return ""
	}
	out := string(d.take(int(n)))
	d.take(1)
	return out
}

func (d *decoder) signature() string {
	n := int(d.byte())
	out := string(d.take(n))
	d.take(1)
	return out
}
