package executil

import "bytes"

// boundedBuffer is an io.Writer that absorbs up to limit bytes and DROPS
// beyond it (recording the overflow) instead of growing without bound or
// breaking the child's writes with EPIPE — the child runs to its own
// conclusion while the capture stays bounded (旧仓 executor boundedBuffer,
// §1 有界采集). The overflow flag surfaces on Result.Truncated so the caller
// knows the captured bytes are a truncation, never a full transcript.
type boundedBuffer struct {
	limit    int
	buf      bytes.Buffer
	overflow bool
}

// Write implements io.Writer. Drops past the limit succeed (the child is
// never punished for the capture policy) and set the overflow marker.
func (b *boundedBuffer) Write(p []byte) (int, error) {
	if room := b.limit - b.buf.Len(); room < len(p) {
		b.overflow = true
		if room > 0 {
			b.buf.Write(p[:room])
		}
		return len(p), nil
	}
	return b.buf.Write(p)
}
