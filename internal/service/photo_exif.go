package service

import (
	"bytes"
	"encoding/binary"
	"io"
)

// jpegOrientation reads the small EXIF orientation field without trusting any
// offsets outside its APP1 segment. Missing or invalid EXIF means unrotated.
func jpegOrientation(r io.Reader) int {
	var start [2]byte
	if _, err := io.ReadFull(r, start[:]); err != nil || start != [2]byte{0xff, 0xd8} {
		return 1
	}
	const maxMetadata = 2_000_000
	consumed := 2
	for consumed < maxMetadata {
		var marker [2]byte
		if _, err := io.ReadFull(r, marker[:]); err != nil || marker[0] != 0xff || marker[1] == 0xda || marker[1] == 0xd9 {
			return 1
		}
		consumed += 2
		if marker[1] == 0x01 || marker[1] >= 0xd0 && marker[1] <= 0xd7 {
			continue
		}
		var length [2]byte
		if _, err := io.ReadFull(r, length[:]); err != nil {
			return 1
		}
		segmentSize := int(binary.BigEndian.Uint16(length[:])) - 2
		consumed += segmentSize + 2
		if segmentSize < 0 || consumed > maxMetadata {
			return 1
		}
		if marker[1] == 0xe1 {
			segment := make([]byte, segmentSize)
			if _, err := io.ReadFull(r, segment); err != nil {
				return 1
			}
			if bytes.HasPrefix(segment, []byte("Exif\x00\x00")) {
				return tiffOrientation(segment[6:])
			}
		} else if _, err := io.CopyN(io.Discard, r, int64(segmentSize)); err != nil {
			return 1
		}
	}
	return 1
}

func tiffOrientation(data []byte) int {
	if len(data) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(data[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 1
	}
	if order.Uint16(data[2:4]) != 42 {
		return 1
	}
	offset := int(order.Uint32(data[4:8]))
	if offset < 8 || offset > len(data)-2 {
		return 1
	}
	count := int(order.Uint16(data[offset:]))
	if count > (len(data)-offset-2)/12 {
		return 1
	}
	for i := 0; i < count; i++ {
		entry := data[offset+2+i*12:][:12]
		if order.Uint16(entry[:2]) == 0x0112 && order.Uint16(entry[2:4]) == 3 && order.Uint32(entry[4:8]) == 1 {
			value := int(order.Uint16(entry[8:10]))
			if value >= 1 && value <= 8 {
				return value
			}
		}
	}
	return 1
}
