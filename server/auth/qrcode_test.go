package auth

import (
	"errors"
	"strings"
	"testing"
)

func TestQRCodeSVGStructure(t *testing.T) {
	text := "otpauth://totp/KNOTIA:alice?secret=JBSWY3DPEHPK3PXP&issuer=KNOTIA&algorithm=SHA1&digits=6&period=30"
	svg, err := QRCodeSVG(text)
	if err != nil {
		t.Fatalf("QRCodeSVG: %v", err)
	}
	if !strings.HasPrefix(svg, "<svg ") || !strings.HasSuffix(svg, "</svg>") {
		t.Fatalf("unexpected SVG envelope: %.80s", svg)
	}
	if !strings.Contains(svg, `<rect width=`) || !strings.Contains(svg, `<path fill="#000000"`) {
		t.Fatalf("SVG missing background/path")
	}
	again, err := QRCodeSVG(text)
	if err != nil || again != svg {
		t.Fatalf("QRCodeSVG is not deterministic")
	}
	other, err := QRCodeSVG(text + "&x=1")
	if err != nil || other == svg {
		t.Fatalf("different payload should produce a different code")
	}
}

func TestQRCodeSVGVersionsAndCapacity(t *testing.T) {
	// Short payload uses version 1 (21 modules + 4-module border on each side).
	small, err := QRCodeSVG("HELLO")
	if err != nil {
		t.Fatalf("small QR: %v", err)
	}
	if !strings.Contains(small, `viewBox="0 0 29 29"`) {
		t.Fatalf("version 1 viewBox missing: %.120s", small)
	}
	// 213 bytes is the version 10-M byte-mode capacity.
	maxPayload := strings.Repeat("a", 213)
	v10, err := QRCodeSVG(maxPayload)
	if err != nil {
		t.Fatalf("v10 capacity payload: %v", err)
	}
	if !strings.Contains(v10, `viewBox="0 0 65 65"`) {
		t.Fatalf("version 10 viewBox missing: %.120s", v10)
	}
	if _, err := QRCodeSVG(strings.Repeat("a", 214)); !errors.Is(err, ErrQRTooLong) {
		t.Fatalf("over-capacity err = %v, want ErrQRTooLong", err)
	}
	if _, err := QRCodeSVG(""); err == nil {
		t.Fatalf("empty payload should fail")
	}
}

func TestQRCodeMatrixFinderAndTiming(t *testing.T) {
	text := "otpauth://totp/KNOTIA:bob?secret=JBSWY3DPEHPK3PXP&issuer=KNOTIA"
	v, err := chooseQRVersion(text)
	if err != nil {
		t.Fatalf("choose version: %v", err)
	}
	data, err := encodeQRData(text, v)
	if err != nil {
		t.Fatalf("encode data: %v", err)
	}
	m := newQRMatrix(17 + 4*v.version)
	m.drawFunctionPatterns(v.version)
	m.drawCodewords(buildQRCodewords(v, data))
	m.applyMask(0)
	m.drawFormatBits(qrFormatBits(0))

	// Finder pattern corners and center are dark; ring is light/dark alternating.
	for _, c := range [][2]int{{0, 0}, {m.size - 1, 0}, {0, m.size - 1}} {
		cx, cy := c[0], c[1]
		if cx != 0 {
			cx = m.size - 7
		}
		if cy != 0 {
			cy = m.size - 7
		}
		if !m.modules[cy][cx] || !m.modules[cy+3][cx+3] {
			t.Fatalf("finder corner/center not dark at %d,%d", cx, cy)
		}
		if m.modules[cy+1][cx+1] {
			t.Fatalf("finder inner ring should be light at %d,%d", cx+1, cy+1)
		}
	}
	// Timing pattern alternates along row 6 and column 6 between finders.
	for i := 8; i < m.size-8; i++ {
		want := i%2 == 0
		if m.modules[6][i] != want || m.modules[i][6] != want {
			t.Fatalf("timing mismatch at %d: row=%v col=%v", i, m.modules[6][i], m.modules[i][6])
		}
	}
	// Dark module is always set.
	if !m.modules[m.size-8][8] {
		t.Fatalf("dark module not set")
	}
}
