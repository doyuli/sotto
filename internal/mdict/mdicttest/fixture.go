// Package mdicttest builds small MDX and MDD files for tests.
package mdicttest

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"hash/adler32"
	"os"
	"sort"
	"strings"
	"unicode"
	"unicode/utf16"
)

// Entry is one MDX entry or one MDD resource.
type Entry struct {
	Key  string
	Data []byte
}

// WriteMDX writes a version 2.0 UTF-8 MDX file with one key block and one
// record block.
func WriteMDX(path string, entries []Entry) error {
	return write(path, entries, false)
}

// WriteMDD writes a version 2.0 UTF-16 MDD file with one key block and one
// record block.
func WriteMDD(path string, entries []Entry) error {
	return write(path, entries, true)
}

func write(path string, entries []Entry, resources bool) error {
	if len(entries) == 0 {
		return fmt.Errorf("fixture: no entries")
	}
	entries = append([]Entry(nil), entries...)
	sort.SliceStable(entries, func(i, j int) bool {
		return sortKey(entries[i].Key, resources) < sortKey(entries[j].Key, resources)
	})

	var records []byte
	offsets := make([]uint64, len(entries))
	for i, entry := range entries {
		offsets[i] = uint64(len(records))
		records = append(records, entry.Data...)
	}

	var keys []byte
	for i, entry := range entries {
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], offsets[i])
		keys = append(keys, b[:]...)
		keys = appendKey(keys, entry.Key, resources)
	}

	keyBlock := compressedBlock(keys, 2)
	recordBlock := compressedBlock(records, 2)

	head := entries[0].Key
	tail := entries[len(entries)-1].Key
	var keyInfo []byte
	var b8 [8]byte
	binary.BigEndian.PutUint64(b8[:], uint64(len(entries)))
	keyInfo = append(keyInfo, b8[:]...)
	keyInfo = appendSizeText(keyInfo, head, resources)
	keyInfo = appendSizeText(keyInfo, tail, resources)
	binary.BigEndian.PutUint64(b8[:], uint64(len(keyBlock)))
	keyInfo = append(keyInfo, b8[:]...)
	binary.BigEndian.PutUint64(b8[:], uint64(len(keys)))
	keyInfo = append(keyInfo, b8[:]...)

	keyInfoBlock := compressedBlock(keyInfo, 2)

	root := "Dictionary"
	encoding := "UTF-8"
	strip := "Yes"
	if resources {
		root = "Library_Data"
		encoding = ""
		strip = "No"
	}
	headerText := fmt.Sprintf(`<%s GeneratedByEngineVersion="2.0" RequiredEngineVersion="2.0" Encrypted="No" Encoding=%q Format="Html" Stripkey=%q KeyCaseSensitive="No" Title="Fixture"/>`, root, encoding, strip)
	header := encodeUTF16LE(headerText + "\x00")

	var out bytes.Buffer
	writeUint32BE(&out, uint32(len(header)))
	out.Write(header)
	writeUint32LE(&out, adler32.Checksum(header))
	var numbers [40]byte
	binary.BigEndian.PutUint64(numbers[0:8], 1)
	binary.BigEndian.PutUint64(numbers[8:16], uint64(len(entries)))
	binary.BigEndian.PutUint64(numbers[16:24], uint64(len(keyInfo)))
	binary.BigEndian.PutUint64(numbers[24:32], uint64(len(keyInfoBlock)))
	binary.BigEndian.PutUint64(numbers[32:40], uint64(len(keyBlock)))
	out.Write(numbers[:])
	writeUint32BE(&out, adler32.Checksum(numbers[:]))
	out.Write(keyInfoBlock)
	out.Write(keyBlock)

	var recordHeader [32]byte
	binary.BigEndian.PutUint64(recordHeader[0:8], 1)
	binary.BigEndian.PutUint64(recordHeader[8:16], uint64(len(entries)))
	binary.BigEndian.PutUint64(recordHeader[16:24], 16)
	binary.BigEndian.PutUint64(recordHeader[24:32], uint64(len(recordBlock)))
	out.Write(recordHeader[:])
	var recordInfo [16]byte
	binary.BigEndian.PutUint64(recordInfo[0:8], uint64(len(recordBlock)))
	binary.BigEndian.PutUint64(recordInfo[8:16], uint64(len(records)))
	out.Write(recordInfo[:])
	out.Write(recordBlock)
	return os.WriteFile(path, out.Bytes(), 0o600)
}

func appendKey(dst []byte, key string, resources bool) []byte {
	if resources {
		dst = append(dst, encodeUTF16LE(key)...)
		return append(dst, 0, 0)
	}
	dst = append(dst, key...)
	return append(dst, 0)
}

func appendSizeText(dst []byte, text string, resources bool) []byte {
	var b [2]byte
	if resources {
		units := utf16.Encode([]rune(text))
		binary.BigEndian.PutUint16(b[:], uint16(len(units)))
		dst = append(dst, b[:]...)
		dst = append(dst, encodeUTF16LE(text)...)
		return append(dst, 0, 0)
	}
	binary.BigEndian.PutUint16(b[:], uint16(len(text)))
	dst = append(dst, b[:]...)
	dst = append(dst, text...)
	return append(dst, 0)
}

func compressedBlock(data []byte, mode uint32) []byte {
	var payload bytes.Buffer
	writer := zlib.NewWriter(&payload)
	_, _ = writer.Write(data)
	_ = writer.Close()
	out := make([]byte, 8, 8+payload.Len())
	binary.LittleEndian.PutUint32(out[0:4], mode)
	binary.BigEndian.PutUint32(out[4:8], adler32.Checksum(data))
	return append(out, payload.Bytes()...)
}

func encodeUTF16LE(text string) []byte {
	units := utf16.Encode([]rune(text))
	out := make([]byte, len(units)*2)
	for i, unit := range units {
		binary.LittleEndian.PutUint16(out[i*2:], unit)
	}
	return out
}

func writeUint32BE(w *bytes.Buffer, value uint32) {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], value)
	w.Write(b[:])
}

func writeUint32LE(w *bytes.Buffer, value uint32) {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], value)
	w.Write(b[:])
}

func sortKey(key string, resources bool) string {
	key = strings.TrimSpace(key)
	key = strings.ToLower(key)
	if resources {
		return key
	}
	var b strings.Builder
	for _, r := range key {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return key
	}
	return b.String()
}
