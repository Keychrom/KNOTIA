package media

import (
	"bytes"
	"encoding/binary"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
)

// ProbeImageDimensions returns the pixel dimensions of a supported image
// (JPEG, PNG, GIF, WebP) or 0, 0 when the format is unsupported or malformed.
func ProbeImageDimensions(contentType string, data []byte) (width, height int) {
	switch contentType {
	case "image/jpeg", "image/png", "image/gif":
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
			return 0, 0
		}
		return cfg.Width, cfg.Height
	case "image/webp":
		return probeWebP(data)
	default:
		return 0, 0
	}
}

func probeWebP(data []byte) (width, height int) {
	if len(data) < 30 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return 0, 0
	}
	offset := 12
	for offset+8 <= len(data) {
		chunk := string(data[offset : offset+4])
		size := int(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
		payload := offset + 8
		if size < 0 || payload+size > len(data) {
			break
		}
		body := data[payload : payload+size]
		switch chunk {
		case "VP8X":
			if len(body) < 10 {
				return 0, 0
			}
			w := int(body[4]) | int(body[5])<<8 | int(body[6])<<16
			h := int(body[7]) | int(body[8])<<8 | int(body[9])<<16
			return w + 1, h + 1
		case "VP8 ":
			if len(body) < 10 || body[3] != 0x9d || body[4] != 0x01 || body[5] != 0x2a {
				return 0, 0
			}
			w := int(binary.LittleEndian.Uint16(body[6:8])) & 0x3fff
			h := int(binary.LittleEndian.Uint16(body[8:10])) & 0x3fff
			return w, h
		case "VP8L":
			if len(body) < 5 || body[0] != 0x2f {
				return 0, 0
			}
			bits := binary.LittleEndian.Uint32(body[1:5])
			w := int(bits&0x3fff) + 1
			h := int((bits>>14)&0x3fff) + 1
			return w, h
		}
		// Chunks are padded to even sizes.
		next := payload + size
		if next%2 == 1 {
			next++
		}
		offset = next
	}
	return 0, 0
}
