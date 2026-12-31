package monitor

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// SplitFrames reads a frames bundle (monitor-v1 "Frames"): each frame as a
// 4-byte big-endian length and that many bytes.
func SplitFrames(b []byte) ([][]byte, error) {
	var out [][]byte
	for len(b) > 0 {
		if len(b) < 4 || len(out) == MaxFrames {
			return nil, errors.New("not a frames bundle")
		}
		n := binary.BigEndian.Uint32(b)
		if n == 0 || uint64(n) > uint64(len(b)-4) {
			return nil, errors.New("not a frames bundle")
		}
		out = append(out, b[4:4+n])
		b = b[4+n:]
	}
	return out, nil
}

// JoinFrames writes frames as a bundle.
func JoinFrames(frames [][]byte) []byte {
	var out []byte
	for _, f := range frames {
		out = binary.BigEndian.AppendUint32(out, uint32(len(f)))
		out = append(out, f...)
	}
	return out
}

// ReencodeFrames draws every frame of an uploaded bundle again, refusing a
// bundle whose frames aren't exactly the ones the record declared.
func ReencodeFrames(raw []byte, sizes [][2]int) ([]byte, error) {
	frames, err := SplitFrames(raw)
	if err != nil {
		return nil, err
	}
	if len(frames) != len(sizes) {
		return nil, fmt.Errorf("the bundle holds %d frames, not the %d its error declared", len(frames), len(sizes))
	}
	for i, f := range frames {
		if sizes[i][0] > MaxFrameSide || sizes[i][1] > MaxFrameSide {
			return nil, fmt.Errorf("frame %d is over %d pixels", i+1, MaxFrameSide)
		}
		if frames[i], err = ReencodeScreenshot(f, sizes[i][0], sizes[i][1]); err != nil {
			return nil, fmt.Errorf("frame %d: %w", i+1, err)
		}
	}
	return JoinFrames(frames), nil
}
