package mdict

import (
	"encoding/binary"
	"math/bits"
)

// decodeKeyIndex handles MDict 2's index-only flag. These blocks derive
// their transform from their own checksum and require no registration key.
func decodeKeyIndex(block []byte) {
	var input [8]byte
	copy(input[:], block[4:8])
	binary.LittleEndian.PutUint32(input[4:], 0x3695)
	key := ripemdIndexKey(input)
	prev := byte(0x36)
	for i, value := range block[8:] {
		block[i+8] = bits.RotateLeft8(value, 4) ^ prev ^ byte(i) ^ key[i%16]
		prev = value
	}
}

var ripemdWords = [2][64]uint8{
	{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 7, 4, 13, 1, 10, 6, 15, 3, 12, 0, 9, 5, 2, 14, 11, 8, 3, 10, 14, 4, 9, 15, 8, 1, 2, 7, 0, 6, 13, 11, 5, 12, 1, 9, 11, 10, 0, 8, 12, 4, 13, 3, 7, 15, 14, 5, 6, 2},
	{5, 14, 7, 0, 9, 2, 11, 4, 13, 6, 15, 8, 1, 10, 3, 12, 6, 11, 3, 7, 0, 13, 5, 10, 14, 15, 8, 12, 4, 9, 1, 2, 15, 5, 1, 3, 7, 14, 6, 9, 11, 8, 12, 2, 10, 0, 4, 13, 8, 6, 4, 1, 3, 11, 15, 0, 5, 12, 2, 13, 9, 7, 10, 14},
}
var ripemdRotations = [2][64]uint8{
	{11, 14, 15, 12, 5, 8, 7, 9, 11, 13, 14, 15, 6, 7, 9, 8, 7, 6, 8, 13, 11, 9, 7, 15, 7, 12, 15, 9, 11, 7, 13, 12, 11, 13, 6, 7, 14, 9, 13, 15, 14, 8, 13, 6, 5, 12, 7, 5, 11, 12, 14, 15, 14, 15, 9, 8, 9, 14, 5, 6, 8, 6, 5, 12},
	{8, 9, 9, 11, 13, 15, 15, 5, 7, 7, 8, 11, 14, 14, 12, 6, 9, 13, 15, 7, 12, 8, 9, 11, 7, 7, 12, 7, 6, 15, 13, 11, 9, 7, 15, 11, 8, 6, 6, 14, 12, 13, 5, 14, 13, 13, 7, 5, 15, 5, 8, 11, 14, 14, 6, 14, 6, 9, 12, 9, 12, 5, 15, 8},
}

func ripemdIndexKey(input [8]byte) [16]byte {
	// RIPEMD-128 of the eight-byte MDict seed always has one padded block.
	data := [16]uint32{binary.LittleEndian.Uint32(input[:4]), binary.LittleEndian.Uint32(input[4:]), 0x80, 14: 64}
	initial := [4]uint32{0x67452301, 0xefcdab89, 0x98badcfe, 0x10325476}
	constants := [2][4]uint32{{0, 0x5a827999, 0x6ed9eba1, 0x8f1bbcdc}, {0x50a28be6, 0x5c4dd124, 0x6d703ef3, 0}}
	var lanes [2][4]uint32
	for lane := range lanes {
		a, b, c, d := initial[0], initial[1], initial[2], initial[3]
		for i := range 64 {
			round := i / 16
			fn := round
			if lane == 1 {
				fn = 3 - round
			}
			var f uint32
			switch fn {
			case 0:
				f = b ^ c ^ d
			case 1:
				f = (b & c) | (^b & d)
			case 2:
				f = (b | ^c) ^ d
			case 3:
				f = (b & d) | (c &^ d)
			}
			a, b, c, d = d, bits.RotateLeft32(a+f+data[ripemdWords[lane][i]]+constants[lane][round], int(ripemdRotations[lane][i])), b, c
		}
		lanes[lane] = [4]uint32{a, b, c, d}
	}
	var key [16]byte
	for i := range 4 {
		binary.LittleEndian.PutUint32(key[i*4:], initial[(i+1)%4]+lanes[0][(i+2)%4]+lanes[1][(i+3)%4])
	}
	return key
}

// decompressLZO decodes the LZO1X stream used by older MDX/MDD blocks.
// Instruction layout is documented at https://docs.kernel.org/staging/lzo.html.
func decompressLZO(src []byte, expected int) ([]byte, error) {
	out := make([]byte, 0, expected)
	state := 0
	read := func() int {
		if len(src) == 0 {
			return -1
		}
		value := int(src[0])
		src = src[1:]
		return value
	}
	literal := func(n int) bool {
		if n < 0 || n > len(src) || n > expected-len(out) {
			return false
		}
		out = append(out, src[:n]...)
		src = src[n:]
		return true
	}
	length := func(n, mask int) int {
		n &= mask
		if n > 0 {
			return n
		}
		n = mask
		for n <= expected {
			value := read()
			if value < 0 {
				return expected + 1
			}
			if value > 0 {
				return n + value
			}
			n += 255
		}
		return expected + 1
	}
	word := func() int {
		if len(src) < 2 {
			return -1
		}
		value := int(binary.LittleEndian.Uint16(src))
		src = src[2:]
		return value
	}
	if len(src) > 0 && src[0] > 17 {
		n := read() - 17
		if !literal(n) {
			return nil, ErrFormat
		}
		state = min(n, 4)
	}
	for len(src) > 0 {
		code := read()
		var n, distance, next int
		switch {
		case code < 16 && state == 0:
			if !literal(3 + length(code, 15)) {
				return nil, ErrFormat
			}
			state = 4
			continue
		case code < 16:
			high := read()
			if high < 0 {
				return nil, ErrFormat
			}
			n, distance, next = 2, 1+(high<<2)+(code>>2), code&3
			if state == 4 {
				n++
				distance += 2048
			}
		case code < 32:
			n = 2 + length(code, 7)
			operand := word()
			if operand < 0 {
				return nil, ErrFormat
			}
			distance, next = 16384+((code&8)<<11)+(operand>>2), operand&3
			if distance == 16384 {
				if n != 3 || len(src) != 0 || len(out) != expected {
					return nil, ErrFormat
				}
				return out, nil
			}
		case code < 64:
			n = 2 + length(code, 31)
			operand := word()
			if operand < 0 {
				return nil, ErrFormat
			}
			distance, next = 1+(operand>>2), operand&3
		default:
			high := read()
			if high < 0 {
				return nil, ErrFormat
			}
			n, distance, next = 1+(code>>5), 1+(high<<3)+((code>>2)&7), code&3
		}
		if distance <= 0 || distance > len(out) || n > expected-len(out) {
			return nil, ErrFormat
		}
		for range n {
			out = append(out, out[len(out)-distance])
		}
		if !literal(next) {
			return nil, ErrFormat
		}
		state = next
	}
	return nil, ErrFormat
}
