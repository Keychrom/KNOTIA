package auth

import (
	"errors"
	"fmt"
	"strings"
)

// ErrQRTooLong is returned when the QR payload exceeds the supported
// capacity (versions 1–10, error correction level M).
var ErrQRTooLong = errors.New("auth: QR payload is too long")

type qrBlock struct {
	dataLen int
	ecLen   int
	count   int
}

type qrVersion struct {
	version int
	blocks  []qrBlock
}

// qrVersionsM lists Reed–Solomon block layouts for byte-mode QR codes with
// error correction level M, versions 1 through 10.
var qrVersionsM = []qrVersion{
	{1, []qrBlock{{16, 10, 1}}},
	{2, []qrBlock{{28, 16, 1}}},
	{3, []qrBlock{{44, 26, 1}}},
	{4, []qrBlock{{32, 18, 2}}},
	{5, []qrBlock{{43, 24, 2}}},
	{6, []qrBlock{{27, 16, 4}}},
	{7, []qrBlock{{31, 18, 4}}},
	{8, []qrBlock{{38, 22, 2}, {39, 22, 2}}},
	{9, []qrBlock{{36, 22, 3}, {37, 22, 2}}},
	{10, []qrBlock{{43, 26, 4}, {44, 26, 1}}},
}

var (
	gfExpTable [512]byte
	gfLogTable [256]int
)

func init() {
	x := 1
	for i := 0; i < 255; i++ {
		gfExpTable[i] = byte(x)
		gfLogTable[x] = i
		x <<= 1
		if x&0x100 != 0 {
			x ^= 0x11D
		}
	}
	for i := 255; i < len(gfExpTable); i++ {
		gfExpTable[i] = gfExpTable[i-255]
	}
}

func gfMul(a, b byte) byte {
	if a == 0 || b == 0 {
		return 0
	}
	return gfExpTable[gfLogTable[a]+gfLogTable[b]]
}

// qrGenerator returns the Reed–Solomon generator polynomial of the given
// degree, highest-degree coefficient first (always 1).
func qrGenerator(degree int) []byte {
	g := []byte{1}
	for i := 0; i < degree; i++ {
		root := gfExpTable[i]
		next := make([]byte, len(g)+1)
		for j, c := range g {
			next[j] ^= c
			next[j+1] ^= gfMul(c, root)
		}
		g = next
	}
	return g
}

// qrRemainder computes the Reed–Solomon error correction codewords for data.
func qrRemainder(data []byte, ecLen int) []byte {
	gen := qrGenerator(ecLen)
	rem := make([]byte, ecLen)
	for _, b := range data {
		factor := b ^ rem[0]
		copy(rem, rem[1:])
		rem[ecLen-1] = 0
		if factor == 0 {
			continue
		}
		for j := 0; j < ecLen; j++ {
			rem[j] ^= gfMul(factor, gen[j+1])
		}
	}
	return rem
}

func qrDataCodewords(v qrVersion) int {
	total := 0
	for _, b := range v.blocks {
		total += b.dataLen * b.count
	}
	return total
}

func qrTotalCodewords(v qrVersion) int {
	total := 0
	for _, b := range v.blocks {
		total += (b.dataLen + b.ecLen) * b.count
	}
	return total
}

func qrCountBits(version int) int {
	if version >= 10 {
		return 16
	}
	return 8
}

func chooseQRVersion(text string) (qrVersion, error) {
	for _, v := range qrVersionsM {
		needed := 4 + qrCountBits(v.version) + len(text)*8
		if needed <= qrDataCodewords(v)*8 {
			return v, nil
		}
	}
	return qrVersion{}, ErrQRTooLong
}

func appendBits(dst *[]bool, value, length int) {
	for i := length - 1; i >= 0; i-- {
		*dst = append(*dst, ((value>>uint(i))&1) != 0)
	}
}

func encodeQRData(text string, v qrVersion) ([]byte, error) {
	data := []byte(text)
	countBits := qrCountBits(v.version)
	capBits := qrDataCodewords(v) * 8
	needed := 4 + countBits + len(data)*8
	if needed > capBits {
		return nil, ErrQRTooLong
	}
	bits := make([]bool, 0, capBits)
	appendBits(&bits, 0b0100, 4) // byte mode
	appendBits(&bits, len(data), countBits)
	for _, b := range data {
		appendBits(&bits, int(b), 8)
	}
	// Terminator (up to 4 zero bits), then pad to a byte boundary.
	terminator := capBits - len(bits)
	if terminator > 4 {
		terminator = 4
	}
	for i := 0; i < terminator; i++ {
		bits = append(bits, false)
	}
	for len(bits)%8 != 0 {
		bits = append(bits, false)
	}
	out := make([]byte, len(bits)/8)
	for i, bit := range bits {
		if bit {
			out[i/8] |= 1 << uint(7-i%8)
		}
	}
	pad := [2]byte{0xEC, 0x11}
	for i := 0; len(out) < qrDataCodewords(v); i++ {
		out = append(out, pad[i%2])
	}
	return out, nil
}

func buildQRCodewords(v qrVersion, data []byte) []byte {
	type block struct {
		data []byte
		ec   []byte
	}
	blocks := make([]block, 0)
	idx := 0
	for _, grp := range v.blocks {
		for i := 0; i < grp.count; i++ {
			d := append([]byte(nil), data[idx:idx+grp.dataLen]...)
			idx += grp.dataLen
			blocks = append(blocks, block{data: d, ec: qrRemainder(d, grp.ecLen)})
		}
	}
	out := make([]byte, 0, qrTotalCodewords(v))
	maxData := 0
	for _, b := range blocks {
		if len(b.data) > maxData {
			maxData = len(b.data)
		}
	}
	for i := 0; i < maxData; i++ {
		for _, b := range blocks {
			if i < len(b.data) {
				out = append(out, b.data[i])
			}
		}
	}
	ecLen := 0
	if len(blocks) > 0 {
		ecLen = len(blocks[0].ec)
	}
	for i := 0; i < ecLen; i++ {
		for _, b := range blocks {
			if i < len(b.ec) {
				out = append(out, b.ec[i])
			}
		}
	}
	return out
}

type qrMatrix struct {
	size       int
	modules    [][]bool
	isFunction [][]bool
}

func newQRMatrix(size int) *qrMatrix {
	m := &qrMatrix{
		size:       size,
		modules:    make([][]bool, size),
		isFunction: make([][]bool, size),
	}
	for y := 0; y < size; y++ {
		m.modules[y] = make([]bool, size)
		m.isFunction[y] = make([]bool, size)
	}
	return m
}

func (m *qrMatrix) clone() *qrMatrix {
	cp := newQRMatrix(m.size)
	for y := 0; y < m.size; y++ {
		copy(cp.modules[y], m.modules[y])
		copy(cp.isFunction[y], m.isFunction[y])
	}
	return cp
}

// setFunction sets a function module. x is the column, y is the row.
func (m *qrMatrix) setFunction(x, y int, dark bool) {
	if x < 0 || x >= m.size || y < 0 || y >= m.size {
		return
	}
	m.modules[y][x] = dark
	m.isFunction[y][x] = true
}

func bitAt(value, index int) bool {
	return ((value >> uint(index)) & 1) != 0
}

func (m *qrMatrix) drawFinderPattern(cx, cy int) {
	for dy := -4; dy <= 4; dy++ {
		for dx := -4; dx <= 4; dx++ {
			dist := dx
			if dist < 0 {
				dist = -dist
			}
			if ady := dy; ady < 0 {
				if -ady > dist {
					dist = -ady
				}
			} else if ady > dist {
				dist = ady
			}
			dark := dist != 2 && dist != 4
			m.setFunction(cx+dx, cy+dy, dark)
		}
	}
}

func (m *qrMatrix) drawAlignmentPattern(cx, cy int) {
	for dy := -2; dy <= 2; dy++ {
		for dx := -2; dx <= 2; dx++ {
			dist := dx
			if dist < 0 {
				dist = -dist
			}
			if ady := dy; ady < 0 {
				if -ady > dist {
					dist = -ady
				}
			} else if ady > dist {
				dist = ady
			}
			m.setFunction(cx+dx, cy+dy, dist != 1)
		}
	}
}

func qrAlignmentPositions(version int) []int {
	switch version {
	case 2:
		return []int{6, 18}
	case 3:
		return []int{6, 22}
	case 4:
		return []int{6, 26}
	case 5:
		return []int{6, 30}
	case 6:
		return []int{6, 34}
	case 7:
		return []int{6, 22, 38}
	case 8:
		return []int{6, 24, 42}
	case 9:
		return []int{6, 26, 46}
	case 10:
		return []int{6, 28, 50}
	default:
		return nil
	}
}

func (m *qrMatrix) drawFunctionPatterns(version int) {
	for i := 0; i < m.size; i++ {
		m.setFunction(6, i, i%2 == 0)
		m.setFunction(i, 6, i%2 == 0)
	}
	m.drawFinderPattern(3, 3)
	m.drawFinderPattern(m.size-4, 3)
	m.drawFinderPattern(3, m.size-4)

	pos := qrAlignmentPositions(version)
	for i := 0; i < len(pos); i++ {
		for j := 0; j < len(pos); j++ {
			if (i == 0 && j == 0) || (i == 0 && j == len(pos)-1) || (i == len(pos)-1 && j == 0) {
				continue
			}
			m.drawAlignmentPattern(pos[i], pos[j])
		}
	}

	// Reserve and draw the first format-information copy with placeholder bits.
	m.drawFormatBits(0)
	if version >= 7 {
		rem := version
		for i := 0; i < 12; i++ {
			rem = (rem << 1) ^ ((rem >> 11) * 0x1F25)
		}
		bits := version<<12 | rem
		for i := 0; i < 18; i++ {
			dark := bitAt(bits, i)
			a := m.size - 11 + i%3
			b := i / 3
			m.setFunction(a, b, dark)
			m.setFunction(b, a, dark)
		}
	}
}

// drawFormatBits writes both 15-bit format information copies for the given
// masked format value (already XORed with the format mask).
func (m *qrMatrix) drawFormatBits(bits int) {
	for i := 0; i <= 5; i++ {
		m.setFunction(8, i, bitAt(bits, i))
	}
	m.setFunction(8, 7, bitAt(bits, 6))
	m.setFunction(8, 8, bitAt(bits, 7))
	m.setFunction(7, 8, bitAt(bits, 8))
	for i := 9; i < 15; i++ {
		m.setFunction(14-i, 8, bitAt(bits, i))
	}
	for i := 0; i < 8; i++ {
		m.setFunction(m.size-1-i, 8, bitAt(bits, i))
	}
	for i := 8; i < 15; i++ {
		m.setFunction(8, m.size-15+i, bitAt(bits, i))
	}
	m.setFunction(8, m.size-8, true)
}

func qrFormatBits(mask int) int {
	// Error correction level M has format bits 00.
	data := mask
	rem := data
	for i := 0; i < 10; i++ {
		rem = (rem << 1) ^ ((rem >> 9) * 0x537)
	}
	return ((data << 10) | rem) ^ 0x5412
}

func (m *qrMatrix) drawCodewords(codewords []byte) {
	totalBits := len(codewords) * 8
	i := 0
	for right := m.size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		upward := ((right + 1) & 2) == 0
		for vert := 0; vert < m.size; vert++ {
			y := vert
			if upward {
				y = m.size - 1 - vert
			}
			for j := 0; j < 2; j++ {
				x := right - j
				if m.isFunction[y][x] {
					continue
				}
				dark := false
				if i < totalBits {
					dark = getByteBit(codewords[i/8], 7-i%8)
				}
				m.modules[y][x] = dark
				i++
			}
		}
	}
}

func getByteBit(b byte, index int) bool {
	return ((b >> uint(index)) & 1) != 0
}

func qrMaskApplies(mask, x, y int) bool {
	switch mask {
	case 0:
		return (x+y)%2 == 0
	case 1:
		return y%2 == 0
	case 2:
		return x%3 == 0
	case 3:
		return (x+y)%3 == 0
	case 4:
		return (y/2+x/3)%2 == 0
	case 5:
		return (x*y)%2+(x*y)%3 == 0
	case 6:
		return ((x*y)%2+(x*y)%3)%2 == 0
	case 7:
		return ((x+y)%2+(x*y)%3)%2 == 0
	}
	return false
}

func (m *qrMatrix) applyMask(mask int) {
	for y := 0; y < m.size; y++ {
		for x := 0; x < m.size; x++ {
			if !m.isFunction[y][x] && qrMaskApplies(mask, x, y) {
				m.modules[y][x] = !m.modules[y][x]
			}
		}
	}
}

func qrMatchPattern(values []bool, offset int, pattern []bool) bool {
	for i, want := range pattern {
		if values[offset+i] != want {
			return false
		}
	}
	return true
}

func qrPenalty(m *qrMatrix) int {
	n := m.size
	penalty := 0
	dark := 0
	runPenalty := func(seq []bool) {
		runColor := seq[0]
		runLen := 1
		for i := 1; i < len(seq); i++ {
			if seq[i] == runColor {
				runLen++
				if runLen == 5 {
					penalty += 3
				} else if runLen > 5 {
					penalty++
				}
			} else {
				runColor = seq[i]
				runLen = 1
			}
		}
	}
	patternA := []bool{true, false, true, true, true, false, true, false, false, false, false}
	patternB := []bool{false, false, false, false, true, false, true, true, true, false, true}
	row := make([]bool, n)
	for y := 0; y < n; y++ {
		copy(row, m.modules[y])
		runPenalty(row)
		for i := 0; i < n; i++ {
			if row[i] {
				dark++
			}
		}
		for x := 0; x <= n-11; x++ {
			if qrMatchPattern(row, x, patternA) || qrMatchPattern(row, x, patternB) {
				penalty += 40
			}
		}
	}
	col := make([]bool, n)
	for x := 0; x < n; x++ {
		for y := 0; y < n; y++ {
			col[y] = m.modules[y][x]
		}
		runPenalty(col)
		for y := 0; y <= n-11; y++ {
			if qrMatchPattern(col, y, patternA) || qrMatchPattern(col, y, patternB) {
				penalty += 40
			}
		}
	}
	for y := 0; y < n-1; y++ {
		for x := 0; x < n-1; x++ {
			c := m.modules[y][x]
			if c == m.modules[y][x+1] && c == m.modules[y+1][x] && c == m.modules[y+1][x+1] {
				penalty += 3
			}
		}
	}
	imbalance := dark*20 - n*n*10
	if imbalance < 0 {
		imbalance = -imbalance
	}
	penalty += (imbalance / (n * n)) * 10
	return penalty
}

func (m *qrMatrix) svg() string {
	const border = 4
	outSize := m.size + border*2
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="240" height="240" shape-rendering="crispEdges" role="img" aria-label="QR code"><rect width="%d" height="%d" fill="#ffffff"/><path fill="#000000" d="`, outSize, outSize, outSize, outSize)
	for y := 0; y < m.size; y++ {
		for x := 0; x < m.size; x++ {
			if m.modules[y][x] {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+border, y+border)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String()
}

// QRCodeSVG encodes text as a byte-mode QR code (error correction level M,
// versions 1–10) and returns it as a standalone SVG string. It returns
// ErrQRTooLong when the payload does not fit.
func QRCodeSVG(text string) (string, error) {
	if text == "" {
		return "", errors.New("auth: QR payload is empty")
	}
	v, err := chooseQRVersion(text)
	if err != nil {
		return "", err
	}
	data, err := encodeQRData(text, v)
	if err != nil {
		return "", err
	}
	codewords := buildQRCodewords(v, data)
	base := newQRMatrix(17 + 4*v.version)
	base.drawFunctionPatterns(v.version)
	base.drawCodewords(codewords)

	bestMask := 0
	bestPenalty := int(^uint(0) >> 1)
	var best *qrMatrix
	for mask := 0; mask < 8; mask++ {
		cand := base.clone()
		cand.applyMask(mask)
		cand.drawFormatBits(qrFormatBits(mask))
		if p := qrPenalty(cand); p < bestPenalty {
			bestPenalty = p
			bestMask = mask
			best = cand
		}
	}
	_ = bestMask
	return best.svg(), nil
}
