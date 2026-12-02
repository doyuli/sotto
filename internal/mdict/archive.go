// Package mdict reads version 2 MDX dictionaries and MDD resource archives.
package mdict

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"hash/adler32"
	"html"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

var ErrFormat = errors.New("unsupported or invalid MDict file")

const (
	maxBlock  = 32 << 20
	maxHeader = 2 << 20
	maxKeys   = 2_000_000
)

type block struct {
	start, compressed, uncompressed, length int64
}

// Archive keeps the source file open while its index and records are read.
type Archive struct {
	file           *os.File
	legacy         bool
	latin1         bool
	indexEncrypted bool
	resource       bool
	stripKey       bool
	plain          bool
	styles         map[string][2]string
	size           int64
	wide           bool
	title          string
	keys           []key
	blocks         []block
}

type key struct {
	offset int64
	end    int64
	folded string
	name   string
}

// Open reads the index of an unencrypted version 2 archive.
func Open(ctx context.Context, path string, resource bool) (*Archive, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() {
		file.Close()
		return nil, ErrFormat
	}
	a := &Archive{file: file, size: info.Size(), wide: resource, resource: resource}
	if err := a.readIndex(ctx); err != nil {
		file.Close()
		return nil, fmt.Errorf("read MDict index: %w", err)
	}
	return a, nil
}

func (a *Archive) Close() error { return a.file.Close() }

func (a *Archive) Title() string { return a.title }

func (a *Archive) readHeader(file *os.File) (int64, error) {
	header, err := a.read(file, 0, 4)
	if err != nil {
		return 0, err
	}
	size := int64(binary.BigEndian.Uint32(header))
	if size < 2 || size > maxHeader || size%2 != 0 {
		return 0, ErrFormat
	}
	header, err = a.read(file, 4, size+4)
	if err != nil {
		return 0, err
	}
	if adler32.Checksum(header[:size]) != binary.LittleEndian.Uint32(header[size:]) {
		return 0, ErrFormat
	}
	var metadata struct {
		StripKey  string `xml:"StripKey,attr"`
		Version   string `xml:"GeneratedByEngineVersion,attr"`
		Encrypted string `xml:"Encrypted,attr"`
		Encoding  string `xml:"Encoding,attr"`
		Title     string `xml:"Title,attr"`
		Format    string `xml:"Format,attr"`
		Style     string `xml:"StyleSheet,attr"`
	}
	text, err := decode(header[:size], true)
	if err != nil {
		return 0, err
	}
	if err := xml.Unmarshal([]byte(strings.TrimPrefix(text, "\uFEFF")), &metadata); err != nil {
		return 0, fmt.Errorf("read metadata: %w", err)
	}
	switch metadata.Version {
	case "1.0", "1.1", "1.2":
		a.legacy = true
	case "2.0":
	default:
		return 0, fmt.Errorf("%w: version %s", ErrFormat, metadata.Version)
	}
	switch strings.ToLower(metadata.Encrypted) {
	case "", "0", "no":
	case "2":
		a.indexEncrypted = true
	default:
		return 0, fmt.Errorf("%w: protected dictionary", ErrFormat)
	}
	a.title = strings.TrimSpace(metadata.Title)
	a.stripKey = !a.resource && strings.EqualFold(metadata.StripKey, "Yes")
	a.plain = strings.EqualFold(metadata.Format, "Text")
	lines := strings.Split(strings.ReplaceAll(metadata.Style, "\r\n", "\n"), "\n")
	if len(lines) >= 3 {
		a.styles = make(map[string][2]string)
		for i := 0; i+2 < len(lines); i += 3 {
			a.styles[strings.TrimSpace(lines[i])] = [2]string{lines[i+1], lines[i+2]}
		}
	}
	encoding := strings.ToUpper(strings.ReplaceAll(metadata.Encoding, "-", ""))
	if !a.resource {
		switch encoding {
		case "", "UTF8":
		case "UTF16", "UTF16LE":
			a.wide = true
		case "ISO88591", "LATIN1", "ASCII":
			a.latin1 = true
		default:
			return 0, fmt.Errorf("%w: encoding %s", ErrFormat, metadata.Encoding)
		}
	}
	return size + 8, nil
}

func (a *Archive) readIndex(ctx context.Context) error {
	headerEnd, err := a.readHeader(a.file)
	if err != nil {
		return err
	}
	keys, pos, err := a.readKeys(ctx, a.file, headerEnd)
	if err != nil {
		return err
	}
	return a.readRecords(a.file, pos, keys)
}

func (a *Archive) read(file *os.File, offset, size int64) ([]byte, error) {
	if offset < 0 || size < 0 || size > maxBlock || size > a.size-offset {
		return nil, ErrFormat
	}
	out := make([]byte, size)
	if _, err := file.ReadAt(out, offset); err != nil {
		return nil, fmt.Errorf("read block: %w", err)
	}
	return out, nil
}

func (a *Archive) unpack(file *os.File, offset, size, expanded int64) ([]byte, error) {
	return a.unpackBlock(file, offset, size, expanded, false)
}

func (a *Archive) unpackBlock(file *os.File, offset, size, expanded int64, encrypted bool) ([]byte, error) {
	if size < 8 || expanded < 0 || expanded > maxBlock {
		return nil, ErrFormat
	}
	b, err := a.read(file, offset, size)
	if err != nil {
		return nil, err
	}
	if encrypted {
		decodeKeyIndex(b)
	}
	var data []byte
	switch binary.BigEndian.Uint32(b) {
	case 0:
		data = b[8:]
	case 0x01000000:
		data, err = decompressLZO(b[8:], int(expanded))
		if err != nil {
			return nil, err
		}
	case 0x02000000:
		reader, err := zlib.NewReader(bytes.NewReader(b[8:]))
		if err != nil {
			return nil, fmt.Errorf("open zlib block: %w", err)
		}
		defer reader.Close()
		data, err = io.ReadAll(io.LimitReader(reader, expanded+1))
		if err != nil {
			return nil, fmt.Errorf("decompress block: %w", err)
		}
	default:
		return nil, ErrFormat
	}
	if int64(len(data)) != expanded || adler32.Checksum(data) != binary.BigEndian.Uint32(b[4:8]) {
		return nil, ErrFormat
	}
	return data, nil
}

func (a *Archive) numberSize() int {
	if a.legacy {
		return 4
	}
	return 8
}

func (a *Archive) number(data []byte) int64 {
	if a.legacy {
		return int64(binary.BigEndian.Uint32(data))
	}
	return int64(binary.BigEndian.Uint64(data))
}

func (a *Archive) readKeys(ctx context.Context, file *os.File, pos int64) ([]key, int64, error) {
	widthNumber := a.numberSize()
	headerSize := 44
	if a.legacy {
		headerSize = 16
	}
	header, err := a.read(file, pos, int64(headerSize))
	if err != nil {
		return nil, 0, err
	}
	if !a.legacy && adler32.Checksum(header[:40]) != binary.BigEndian.Uint32(header[40:]) {
		return nil, 0, ErrFormat
	}
	blocks, count := a.number(header), a.number(header[widthNumber:])
	if blocks <= 0 || count < blocks || count > maxKeys {
		return nil, 0, ErrFormat
	}
	pos += int64(headerSize)
	var index []byte
	var packed int64
	if a.legacy {
		size := a.number(header[8:])
		packed = a.number(header[12:])
		index, err = a.read(file, pos, size)
		pos += size
	} else {
		expanded, size := a.number(header[16:]), a.number(header[24:])
		packed = a.number(header[32:])
		index, err = a.unpackBlock(file, pos, size, expanded, a.indexEncrypted)
		pos += size
	}
	if err != nil {
		return nil, 0, err
	}
	if packed < 0 {
		return nil, 0, ErrFormat
	}
	if packed > a.size-pos {
		return nil, 0, ErrFormat
	}
	end := pos + packed
	width := 1
	if a.wide {
		width = 2
	}
	keys := make([]key, 0, count)
	for range blocks {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		if len(index) < widthNumber {
			return nil, 0, ErrFormat
		}
		n := a.number(index)
		index = index[widthNumber:]
		for range 2 {
			if a.legacy && len(index) > 0 {
				skip := 1 + width*int(index[0])
				if skip > len(index) {
					return nil, 0, ErrFormat
				}
				index = index[skip:]
				continue
			}
			if len(index) < 2 {
				return nil, 0, ErrFormat
			}
			skip := 2 + width*(int(binary.BigEndian.Uint16(index))+1)
			if skip > len(index) {
				return nil, 0, ErrFormat
			}
			index = index[skip:]
		}
		if len(index) < widthNumber*2 || n <= 0 || n > count-int64(len(keys)) {
			return nil, 0, ErrFormat
		}
		compressed, raw := a.number(index), a.number(index[widthNumber:])
		index = index[widthNumber*2:]
		if compressed > end-pos {
			return nil, 0, ErrFormat
		}
		data, err := a.unpack(file, pos, compressed, raw)
		if err != nil {
			return nil, 0, err
		}
		pos += compressed
		for range n {
			if len(data) < widthNumber+width {
				return nil, 0, ErrFormat
			}
			offset := a.number(data)
			data = data[widthNumber:]
			var term int
			if width == 1 {
				term = bytes.IndexByte(data, 0)
			} else {
				for term+1 < len(data) && (data[term] != 0 || data[term+1] != 0) {
					term += 2
				}
			}
			if term < 0 || term+width > len(data) {
				return nil, 0, ErrFormat
			}
			name, err := a.decode(data[:term])
			if err != nil {
				return nil, 0, err
			}
			keys = append(keys, key{offset: offset, name: name, folded: a.fold(name)})
			data = data[term+width:]
		}
		if len(data) != 0 {
			return nil, 0, ErrFormat
		}
	}
	if int64(len(keys)) != count || len(index) != 0 || pos != end {
		return nil, 0, ErrFormat
	}
	return keys, pos, nil
}

func (a *Archive) readRecords(file *os.File, pos int64, keys []key) error {
	width := a.numberSize()
	headerSize := int64(width * 4)
	header, err := a.read(file, pos, headerSize)
	if err != nil {
		return err
	}
	count, entries, size, packed := a.number(header), a.number(header[width:]), a.number(header[width*2:]), a.number(header[width*3:])
	pair := int64(width * 2)
	if count <= 0 || count > maxBlock/pair || entries != int64(len(keys)) || size != count*pair || packed < 0 {
		return ErrFormat
	}
	index, err := a.read(file, pos+headerSize, size)
	if err != nil {
		return err
	}
	pos += headerSize + size
	if packed > a.size-pos {
		return ErrFormat
	}
	end := pos + packed
	var offset int64
	for len(index) > 0 {
		c, u := a.number(index), a.number(index[width:])
		index = index[pair:]
		if c < 8 || c > end-pos || u <= 0 || u > maxBlock {
			return ErrFormat
		}
		a.blocks = append(a.blocks, block{start: pos, compressed: c, uncompressed: offset, length: u})
		pos += c
		offset += u
	}
	if pos != end {
		return ErrFormat
	}
	sort.SliceStable(keys, func(i, j int) bool { return keys[i].offset < keys[j].offset })
	if keys[0].offset < 0 || keys[len(keys)-1].offset > offset {
		return ErrFormat
	}
	for i := len(keys) - 1; i >= 0; i-- {
		keys[i].end = offset
		if i > 0 && keys[i-1].offset < keys[i].offset {
			offset = keys[i].offset
		}
	}
	sort.SliceStable(keys, func(i, j int) bool { return keys[i].folded < keys[j].folded })
	a.keys = keys
	return nil
}

func (a *Archive) decode(b []byte) (string, error) {
	if a.latin1 {
		b = bytes.TrimRight(b, "\x00")
		out := make([]byte, 0, len(b))
		for _, c := range b {
			out = utf8.AppendRune(out, rune(c))
		}
		return string(out), nil
	}
	return decode(b, a.wide)
}

func decode(b []byte, wide bool) (string, error) {
	if !wide {
		if !utf8.Valid(b) {
			return "", ErrFormat
		}
		return strings.TrimRight(string(b), "\x00"), nil
	}
	if len(b)%2 != 0 {
		return "", ErrFormat
	}
	units := make([]uint16, len(b)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(b[i*2:])
	}
	return strings.TrimRight(string(utf16.Decode(units)), "\x00"), nil
}

func (a *Archive) fold(value string) string {
	value = strings.TrimSpace(value)
	if a.resource {
		value = strings.TrimLeft(strings.ReplaceAll(value, "\\", "/"), "/")
	} else if a.stripKey {
		value = strings.Map(func(r rune) rune {
			if unicode.IsPunct(r) || unicode.IsSpace(r) {
				return -1
			}
			return r
		}, value)
	}
	return strings.ToLower(value)
}

func (a *Archive) find(word string) []key {
	folded := a.fold(word)
	start := sort.Search(len(a.keys), func(i int) bool { return a.keys[i].folded >= folded })
	end := sort.Search(len(a.keys), func(i int) bool { return a.keys[i].folded > folded })
	matches := a.keys[start:end]
	var exact []key
	for _, entry := range matches {
		if entry.name == word {
			exact = append(exact, entry)
		}
	}
	if len(exact) != 0 {
		return exact
	}
	return matches
}

func (a *Archive) record(entry key) ([]byte, error) {
	if entry.end-entry.offset > maxBlock {
		return nil, ErrFormat
	}
	start := sort.Search(len(a.blocks), func(i int) bool {
		b := a.blocks[i]
		return b.uncompressed+b.length > entry.offset
	})
	var out []byte
	for _, b := range a.blocks[start:] {
		if b.uncompressed >= entry.end {
			break
		}
		data, err := a.unpack(a.file, b.start, b.compressed, b.length)
		if err != nil {
			return nil, err
		}
		part := data[max(entry.offset-b.uncompressed, 0):min(entry.end-b.uncompressed, b.length)]
		if len(part) == int(entry.end-entry.offset) {
			return part, nil
		}
		out = append(out, part...)
	}
	return out, nil
}

func (a *Archive) articles(ctx context.Context, word string) ([]string, error) {
	pending := []string{word}
	seen := map[string]bool{}
	bodySeen := map[string]bool{}
	var result []string
	total := 0
	for len(pending) > 0 && len(seen) < 64 && len(result) < 64 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		word := pending[0]
		pending = pending[1:]
		if word == "" || seen[word] {
			continue
		}
		seen[word] = true
		for _, entry := range a.find(word) {
			if len(result) >= 64 {
				break
			}
			raw, err := a.record(entry)
			if err != nil {
				return nil, err
			}
			body, err := a.decode(raw)
			if err != nil {
				return nil, err
			}
			body = strings.TrimSpace(body)
			if target, ok := strings.CutPrefix(body, "@@@LINK="); ok {
				if len(pending) < 64 {
					pending = append(pending, strings.TrimSpace(target))
				}
			} else if body != "" && !bodySeen[body] {
				bodySeen[body] = true
				body = a.renderBody(body)
				total += len(body)
				if total > maxBlock {
					return nil, fmt.Errorf("%w: combined article is too large", ErrFormat)
				}
				result = append(result, body)
			}
		}
	}
	return result, nil
}

var styleMarker = regexp.MustCompile("`([0-9]+)`")

func (a *Archive) renderBody(body string) string {
	if a.plain {
		return "<pre>" + html.EscapeString(body) + "</pre>"
	}
	if len(a.styles) == 0 {
		return body
	}
	closing := ""
	body = styleMarker.ReplaceAllStringFunc(body, func(marker string) string {
		style, ok := a.styles[marker[1:len(marker)-1]]
		if !ok {
			return marker
		}
		prefix := closing + style[0]
		closing = style[1]
		return prefix
	})
	return body + closing
}

func (a *Archive) asset(name string) ([]byte, error) {
	entries := a.find(name)
	if len(entries) == 0 {
		return nil, os.ErrNotExist
	}
	return a.record(entries[0])
}
