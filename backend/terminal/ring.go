package terminal

import "bytes"

// scrollbackBytes is how much of a session's output Go keeps (AGT-002).
//
// Enough for several thousand lines of an agent's transcript. It is what lets the renderer unmount
// a pane nobody is looking at and rebuild it later: the memory cost of a hidden session is this
// buffer, not a live xterm with its own scrollback and canvas.
const scrollbackBytes = 2 << 20

// ring is a fixed-size byte buffer that keeps the most recent bytes written to it.
//
// Writes are O(len(p)) with no allocation after construction; the buffer never grows. It is not
// safe for concurrent use — the session guards it.
type ring struct {
	buf []byte
	// head is where the next byte goes; size is how many bytes are held (≤ len(buf)).
	head, size int
	// total counts every byte ever written, so a reader can tell where a snapshot ends in the
	// stream — the offset the renderer compares `terminal:output` events against.
	total int64
}

func newRing(capacity int) *ring {
	return &ring{buf: make([]byte, capacity)}
}

// write appends p, overwriting the oldest bytes once the buffer is full. A string rather than a
// slice because that is what the read loop produces, and `copy` takes one without converting.
func (r *ring) write(p string) {
	r.total += int64(len(p))
	capacity := len(r.buf)
	if len(p) >= capacity {
		// Only the tail survives; copy it in one go and restart at the beginning.
		copy(r.buf, p[len(p)-capacity:])
		r.head, r.size = 0, capacity
		return
	}
	n := copy(r.buf[r.head:], p)
	if n < len(p) {
		copy(r.buf, p[n:])
	}
	r.head = (r.head + len(p)) % capacity
	r.size = min(r.size+len(p), capacity)
}

// snapshot returns the held bytes in order, and the stream offset they end at.
//
// Once the buffer has wrapped, the oldest byte is somewhere in the middle of a line — possibly of
// an escape sequence or a multi-byte character — so everything before the first newline is
// dropped. Replaying half a colour sequence paints the rest of the screen in the wrong colour.
func (r *ring) snapshot() ([]byte, int64) {
	out := make([]byte, r.size)
	start := (r.head - r.size + len(r.buf)) % len(r.buf)
	n := copy(out, r.buf[start:min(start+r.size, len(r.buf))])
	copy(out[n:], r.buf[:r.size-n])

	if r.total > int64(r.size) {
		if cut := bytes.IndexByte(out, '\n'); cut >= 0 {
			out = out[cut+1:]
		}
	}
	return out, r.total
}
