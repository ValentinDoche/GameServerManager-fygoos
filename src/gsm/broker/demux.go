package broker

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"time"

	"gameservermanager-fygoos/gsm/wire"
)

const maxChunk = 32 << 10

// demux reads the output of a container without a terminal: frames of an
// 8-byte header (stream, 3 zeros, length) and data that starts with a
// timestamp. Long frames are passed on in pieces: the length is never trusted
// for an allocation.
func demux(r io.Reader, each func(wire.Chunk)) error {
	var head [8]byte
	for {
		if _, err := io.ReadFull(r, head[:]); err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		if head[0] > 2 || head[1] != 0 || head[2] != 0 || head[3] != 0 {
			return fmt.Errorf("bad frame header % x", head)
		}
		left := int64(binary.BigEndian.Uint32(head[4:]))
		var at time.Time
		for first := true; left > 0; first = false {
			b := make([]byte, min(left, maxChunk))
			if _, err := io.ReadFull(r, b); err != nil {
				return err
			}
			left -= int64(len(b))
			if first {
				if stamp, rest, ok := bytes.Cut(b, []byte(" ")); ok {
					if t, err := time.Parse(time.RFC3339Nano, string(stamp)); err == nil {
						at, b = t, rest
					}
				}
			}
			each(wire.Chunk{Time: at, Stderr: head[0] == 2, Data: b})
		}
	}
}
