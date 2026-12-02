// Package mdict reads the MDX and MDD containers used by MDict dictionaries.
//
// The reader supports the version 2 container: zlib or uncompressed blocks,
// UTF-8 MDX keys and UTF-16 MDD resource keys. It keeps the key and record
// indexes in memory and decompresses only the blocks a lookup needs.
package mdict

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"hash/adler32"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf16"
)

var (
	ErrEncrypted              = errors.New("mdict: dictionary is encrypted")
	ErrNotFound               = errors.New("mdict: entry not found")
	ErrUnsupportedCompression = errors.New("mdict: LZO compression is not supported")
	ErrUnsupportedEncoding    = errors.New("mdict: unsupported key encoding")
	ErrUnsupportedVersion     = errors.New("mdict: unsupported MDict version")
)

const (
	headerLimit   = 4 << 20
	indexLimit    = 64 << 20
	blockLimit    = 64 << 20
	recordInfoMax = 1 << 20
)

// Header is the XML header of an MDX or MDD file.
type Header struct {
	XMLName                  xml.Name
	GeneratedByEngineVersion string `xml:"GeneratedByEngineVersion,attr"`
	RequiredEngineVersion    string `xml:"RequiredEngineVersion,attr"`
	Encrypted                string `xml:"Encrypted,attr"`
	Encoding                 string `xml:"Encoding,attr"`
	Format                   string `xml:"Format,attr"`
	Title                    string `xml:"Title,attr"`
	StripKey                 string `xml:"Stripkey,attr"`
	KeyCaseSensitive         string `xml:"KeyCaseSensitive,attr"`
}

type textEncoding uint8

const (
	encodingUTF8 textEncoding = iota
	encodingUTF16LE
)

func (e textEncoding) terminatorSize() int {
	if e == encodingUTF16LE {
		return 2
	}
	return 1
}

func (e textEncoding) charSize() int {
	if e == encodingUTF16LE {
		return 2
	}
	return 1
}

func (e textEncoding) decode(b []byte) (string, error) {
	switch e {
	case encodingUTF8:
		return strings.TrimRight(string(b), "\x00"), nil
	case encodingUTF16LE:
		if len(b)%2 != 0 {
			return "", fmt.Errorf("mdict: odd UTF-16 text length %d", len(b))
		}
		units := make([]uint16, len(b)/2)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(b[i*2:])
		}
		return strings.TrimRight(string(utf16.Decode(units)), "\x00"), nil
	default:
		return "", ErrUnsupportedEncoding
	}
}

type keyBlockInfo struct {
	count      uint64
	head       string
	tail       string
	headSort   string
	tailSort   string
	compSize   uint64
	decompSize uint64
	offset     int64
}

type recordBlockInfo struct {
	compSize   uint64
	decompSize uint64
	offset     int64
	dataOffset int64
}

type keyEntry struct {
	offset int64
	key    string
	norm   string
	sort   string
}

// Dictionary is one opened MDX or MDD file.
type Dictionary struct {
	path     string
	file     *os.File
	header   Header
	encoding textEncoding

	entries      uint64
	keyBlocks    []keyBlockInfo
	recordBlocks []recordBlockInfo
	totalRecords int64

	mu               sync.Mutex
	keyCacheIndex    int
	keyCache         []keyEntry
	recordCacheIndex int
	recordCache      []byte
}

// Entry is one MDX record.
type Entry struct {
	Key  string
	HTML string
}

// Open opens and indexes an MDX or MDD file. Repeated opens of an unchanged
// file reuse the parsed index.
func Open(path string) (*Dictionary, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve dictionary path: %w", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("open dictionary %s: %w", filepath.Base(abs), err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("dictionary %s is a directory", filepath.Base(abs))
	}

	openCache.Lock()
	defer openCache.Unlock()
	if cached, ok := openCache.entries[abs]; ok && cached.size == info.Size() && cached.modTime.Equal(info.ModTime()) {
		return cached.dict, cached.err
	}

	dict, err := open(abs)
	openCache.entries[abs] = cachedDictionary{size: info.Size(), modTime: info.ModTime(), dict: dict, err: err}
	return dict, err
}

// Validate checks that path is a readable MDX or MDD file.
func Validate(path string) error {
	dict, err := Open(path)
	if err != nil {
		return err
	}
	if dict.entries == 0 {
		return fmt.Errorf("mdict: dictionary has no entries")
	}
	return nil
}

// CloseAll closes every cached dictionary. It is used by tests and by a
// controlled shutdown; lookups reopen files as needed.
func CloseAll() {
	openCache.Lock()
	for _, cached := range openCache.entries {
		if cached.dict != nil {
			_ = cached.dict.file.Close()
		}
	}
	openCache.entries = make(map[string]cachedDictionary)
	openCache.Unlock()
	resourceSets.Lock()
	resourceSets.items = make(map[string]*ResourceSet)
	resourceSets.Unlock()
}

type cachedDictionary struct {
	size    int64
	modTime time.Time
	dict    *Dictionary
	err     error
}

var openCache struct {
	sync.Mutex
	entries map[string]cachedDictionary
}

func init() {
	openCache.entries = make(map[string]cachedDictionary)
}

func open(path string) (*Dictionary, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open dictionary %s: %w", filepath.Base(path), err)
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("stat dictionary %s: %w", filepath.Base(path), err)
	}
	size := info.Size()
	d := &Dictionary{path: path, file: f, keyCacheIndex: -1, recordCacheIndex: -1}
	if err := d.readHeader(size); err != nil {
		f.Close()
		return nil, err
	}
	if err := d.readIndex(size); err != nil {
		f.Close()
		return nil, err
	}
	return d, nil
}

func (d *Dictionary) readHeader(size int64) error {
	if size < 4+4+40+4 {
		return fmt.Errorf("mdict: file %s is too short", filepath.Base(d.path))
	}
	b, err := readAt(d.file, 0, 4)
	if err != nil {
		return fmt.Errorf("read header size: %w", err)
	}
	headerSize := int64(binary.BigEndian.Uint32(b))
	if headerSize <= 0 || headerSize > headerLimit || headerSize+4+4+40+4 > size {
		return fmt.Errorf("mdict: invalid header size %d", headerSize)
	}
	headerBytes, err := readAt(d.file, 4, headerSize)
	if err != nil {
		return fmt.Errorf("read header: %w", err)
	}
	headerAdler, err := readAt(d.file, 4+headerSize, 4)
	if err != nil {
		return fmt.Errorf("read header checksum: %w", err)
	}
	if got, want := binary.LittleEndian.Uint32(headerAdler), adler32.Checksum(headerBytes); got != want {
		return fmt.Errorf("mdict: header checksum mismatch")
	}
	text := decodeUTF16LE(headerBytes)
	if text == "" {
		return fmt.Errorf("mdict: empty header")
	}
	if err := xml.Unmarshal([]byte(text), &d.header); err != nil {
		return fmt.Errorf("parse dictionary header: %w", err)
	}
	if encrypted(d.header.Encrypted) {
		return ErrEncrypted
	}
	version, err := parseVersion(d.header.GeneratedByEngineVersion)
	if err != nil {
		return err
	}
	if version < 2 {
		return fmt.Errorf("%w: version %s", ErrUnsupportedVersion, d.header.GeneratedByEngineVersion)
	}
	if strings.EqualFold(filepath.Ext(d.path), ".mdd") {
		d.encoding = encodingUTF16LE
		return nil
	}
	encoding := strings.ToUpper(strings.TrimSpace(d.header.Encoding))
	switch encoding {
	case "", "UTF-8", "UTF8":
		d.encoding = encodingUTF8
	case "UTF-16", "UTF-16LE", "UTF16", "UTF16LE":
		d.encoding = encodingUTF16LE
	default:
		return fmt.Errorf("%w: %s", ErrUnsupportedEncoding, d.header.Encoding)
	}
	return nil
}

func (d *Dictionary) readIndex(size int64) error {
	headerSize := int64(0)
	b, err := readAt(d.file, 0, 4)
	if err != nil {
		return fmt.Errorf("read header size: %w", err)
	}
	headerSize = int64(binary.BigEndian.Uint32(b))
	numbersOffset := 4 + headerSize + 4
	numbers, err := readAt(d.file, numbersOffset, 40)
	if err != nil {
		return fmt.Errorf("read dictionary index header: %w", err)
	}
	checksum, err := readAt(d.file, numbersOffset+40, 4)
	if err != nil {
		return fmt.Errorf("read dictionary index checksum: %w", err)
	}
	if got, want := binary.BigEndian.Uint32(checksum), adler32.Checksum(numbers); got != want {
		return fmt.Errorf("mdict: index header checksum mismatch")
	}

	numKeyBlocks := binary.BigEndian.Uint64(numbers[0:8])
	d.entries = binary.BigEndian.Uint64(numbers[8:16])
	keyInfoDecompressed := binary.BigEndian.Uint64(numbers[16:24])
	keyInfoCompressed := binary.BigEndian.Uint64(numbers[24:32])
	keyBlockSize := binary.BigEndian.Uint64(numbers[32:40])
	if numKeyBlocks == 0 || d.entries == 0 {
		return fmt.Errorf("mdict: dictionary index is empty")
	}
	if keyInfoCompressed < 8 || keyInfoCompressed > uint64(indexLimit) || keyInfoDecompressed > uint64(indexLimit) {
		return fmt.Errorf("mdict: invalid key index sizes")
	}
	keyInfoStart := numbersOffset + 44
	if keyInfoStart+int64(keyInfoCompressed)+int64(keyBlockSize) > size {
		return fmt.Errorf("mdict: key blocks exceed the file")
	}
	keyInfo, err := readAt(d.file, keyInfoStart, int64(keyInfoCompressed))
	if err != nil {
		return fmt.Errorf("read key index: %w", err)
	}
	if len(keyInfo) < 8 {
		return fmt.Errorf("mdict: key index is too short")
	}
	blockType := binary.LittleEndian.Uint32(keyInfo[0:4])
	adler := binary.BigEndian.Uint32(keyInfo[4:8])
	var raw []byte
	switch blockType {
	case 0:
		raw = keyInfo[8:]
	case 2:
		raw, err = inflate(keyInfo[8:], int64(keyInfoDecompressed))
		if err != nil {
			return fmt.Errorf("decompress key index: %w", err)
		}
	default:
		if blockType == 1 {
			return ErrUnsupportedCompression
		}
		return fmt.Errorf("mdict: unknown key index compression %d", blockType)
	}
	if got := adler32.Checksum(raw); got != adler {
		return fmt.Errorf("mdict: key index checksum mismatch")
	}
	if uint64(len(raw)) != keyInfoDecompressed {
		return fmt.Errorf("mdict: key index size %d, want %d", len(raw), keyInfoDecompressed)
	}
	if err := d.parseKeyInfo(raw); err != nil {
		return err
	}

	keyBlockStart := keyInfoStart + int64(keyInfoCompressed)
	offset := keyBlockStart
	for i := range d.keyBlocks {
		d.keyBlocks[i].offset = offset
		offset += int64(d.keyBlocks[i].compSize)
	}
	if offset != keyBlockStart+int64(keyBlockSize) {
		return fmt.Errorf("mdict: key block sizes do not match the header")
	}

	recordOffset := keyBlockStart + int64(keyBlockSize)
	if recordOffset+32 > size {
		return fmt.Errorf("mdict: record index is missing")
	}
	recordHeader, err := readAt(d.file, recordOffset, 32)
	if err != nil {
		return fmt.Errorf("read record index header: %w", err)
	}
	numRecordBlocks := binary.BigEndian.Uint64(recordHeader[0:8])
	recordEntries := binary.BigEndian.Uint64(recordHeader[8:16])
	recordInfoSize := binary.BigEndian.Uint64(recordHeader[16:24])
	recordBlockSize := binary.BigEndian.Uint64(recordHeader[24:32])
	if recordEntries != d.entries {
		return fmt.Errorf("mdict: record count %d, want %d", recordEntries, d.entries)
	}
	if numRecordBlocks == 0 || numRecordBlocks > recordInfoMax || recordInfoSize != numRecordBlocks*16 {
		return fmt.Errorf("mdict: invalid record index")
	}
	infoBytes, err := readAt(d.file, recordOffset+32, int64(recordInfoSize))
	if err != nil {
		return fmt.Errorf("read record index: %w", err)
	}
	dataOffset := recordOffset + 32 + int64(recordInfoSize)
	if dataOffset+int64(recordBlockSize) > size {
		return fmt.Errorf("mdict: record blocks exceed the file")
	}
	d.recordBlocks = make([]recordBlockInfo, 0, numRecordBlocks)
	offset = dataOffset
	var total int64
	for i := uint64(0); i < numRecordBlocks; i++ {
		at := int(i * 16)
		comp := binary.BigEndian.Uint64(infoBytes[at : at+8])
		decomp := binary.BigEndian.Uint64(infoBytes[at+8 : at+16])
		if comp < 8 || comp > uint64(blockLimit) || decomp > uint64(blockLimit) {
			return fmt.Errorf("mdict: invalid record block sizes")
		}
		d.recordBlocks = append(d.recordBlocks, recordBlockInfo{
			compSize: comp, decompSize: decomp, offset: offset, dataOffset: total,
		})
		offset += int64(comp)
		total += int64(decomp)
	}
	if offset != dataOffset+int64(recordBlockSize) {
		return fmt.Errorf("mdict: record block sizes do not match the header")
	}
	d.totalRecords = total
	return nil
}

func (d *Dictionary) parseKeyInfo(data []byte) error {
	pos := 0
	var entries uint64
	for pos < len(data) {
		if pos+10 > len(data) {
			return fmt.Errorf("mdict: truncated key index")
		}
		count := binary.BigEndian.Uint64(data[pos : pos+8])
		pos += 8
		headSize := int(binary.BigEndian.Uint16(data[pos : pos+2]))
		pos += 2
		headBytes := headSize * d.encoding.charSize()
		if headBytes < 0 || pos+headBytes+d.encoding.terminatorSize() > len(data) {
			return fmt.Errorf("mdict: truncated key index head")
		}
		head, err := d.encoding.decode(data[pos : pos+headBytes])
		if err != nil {
			return err
		}
		pos += headBytes + d.encoding.terminatorSize()
		if pos+2 > len(data) {
			return fmt.Errorf("mdict: truncated key index tail size")
		}
		tailSize := int(binary.BigEndian.Uint16(data[pos : pos+2]))
		pos += 2
		tailBytes := tailSize * d.encoding.charSize()
		if tailBytes < 0 || pos+tailBytes+d.encoding.terminatorSize() > len(data) {
			return fmt.Errorf("mdict: truncated key index tail")
		}
		tail, err := d.encoding.decode(data[pos : pos+tailBytes])
		if err != nil {
			return err
		}
		pos += tailBytes + d.encoding.terminatorSize()
		if pos+16 > len(data) {
			return fmt.Errorf("mdict: truncated key block sizes")
		}
		comp := binary.BigEndian.Uint64(data[pos : pos+8])
		decomp := binary.BigEndian.Uint64(data[pos+8 : pos+16])
		pos += 16
		if comp < 8 || comp > uint64(blockLimit) || decomp > uint64(blockLimit) {
			return fmt.Errorf("mdict: invalid key block sizes")
		}
		d.keyBlocks = append(d.keyBlocks, keyBlockInfo{
			count: count, head: head, tail: tail,
			headSort: d.sortKey(head), tailSort: d.sortKey(tail),
			compSize: comp, decompSize: decomp,
		})
		entries += count
	}
	if entries != d.entries {
		return fmt.Errorf("mdict: key index has %d entries, want %d", entries, d.entries)
	}
	return nil
}

// Header returns the parsed XML header.
func (d *Dictionary) Header() Header { return d.header }

// Path returns the absolute path of the dictionary file.
func (d *Dictionary) Path() string { return d.path }

// Lookup returns the record whose key matches word, ignoring case and
// surrounding whitespace.
func (d *Dictionary) Lookup(word string) (*Entry, error) {
	return d.lookup(word, 0)
}

// lookup follows MDict redirect records such as "@@@LINK=apple", which
// dictionaries use for inflections and spelling variants.
func (d *Dictionary) lookup(word string, depth int) (*Entry, error) {
	if normalizeKey(word) == "" {
		return nil, ErrNotFound
	}
	if depth > 8 {
		return nil, fmt.Errorf("mdict: too many redirects for %q", word)
	}
	block, index, err := d.findKey(word)
	if err != nil {
		return nil, err
	}
	keys, err := d.loadKeyBlock(block)
	if err != nil {
		return nil, err
	}
	start := keys[index].offset
	end, err := d.keyEnd(block, index, keys)
	if err != nil {
		return nil, err
	}
	raw, err := d.readRecord(start, end)
	if err != nil {
		return nil, err
	}
	html, err := d.encoding.decode(raw)
	if err != nil {
		return nil, err
	}
	if target, ok := redirectTarget(html); ok {
		return d.lookup(target, depth+1)
	}
	return &Entry{Key: keys[index].key, HTML: html}, nil
}

func redirectTarget(html string) (string, bool) {
	text := strings.TrimSpace(html)
	const prefix = "@@@LINK="
	if !strings.HasPrefix(text, prefix) {
		return "", false
	}
	target := strings.TrimSpace(strings.TrimPrefix(text, prefix))
	if i := strings.IndexAny(target, "\r\n"); i >= 0 {
		target = strings.TrimSpace(target[:i])
	}
	return target, target != ""
}

// LookupResource returns the bytes of a resource key in an MDD file.
func (d *Dictionary) LookupResource(name string) ([]byte, string, error) {
	if normalizeKey(name) == "" {
		return nil, "", ErrNotFound
	}
	clean := strings.ReplaceAll(name, "/", `\`)
	variants := []string{name, clean, `\` + strings.TrimLeft(clean, `\`)}
	var lastErr error
	for _, variant := range variants {
		block, index, err := d.findKey(variant)
		if errors.Is(err, ErrNotFound) {
			lastErr = err
			continue
		}
		if err != nil {
			return nil, "", err
		}
		keys, err := d.loadKeyBlock(block)
		if err != nil {
			return nil, "", err
		}
		start := keys[index].offset
		end, err := d.keyEnd(block, index, keys)
		if err != nil {
			return nil, "", err
		}
		raw, err := d.readRecord(start, end)
		if err != nil {
			return nil, "", err
		}
		return raw, keys[index].key, nil
	}
	if lastErr == nil {
		lastErr = ErrNotFound
	}
	return nil, "", lastErr
}

func (d *Dictionary) findKey(word string) (int, int, error) {
	if len(d.keyBlocks) == 0 {
		return 0, 0, ErrNotFound
	}
	targetNorm := normalizeKey(word)
	targetSort := d.sortKey(word)
	if targetSort == "" {
		return 0, 0, ErrNotFound
	}
	block := sort.Search(len(d.keyBlocks), func(i int) bool {
		return d.keyBlocks[i].tailSort >= targetSort
	})
	if block == len(d.keyBlocks) {
		block = len(d.keyBlocks) - 1
	}
	candidates := []int{block}
	if block+1 < len(d.keyBlocks) {
		candidates = append(candidates, block+1)
	}
	if block > 0 {
		candidates = append(candidates, block-1)
	}
	for _, candidate := range candidates {
		keys, err := d.loadKeyBlock(candidate)
		if err != nil {
			return 0, 0, err
		}
		index := sort.Search(len(keys), func(i int) bool { return keys[i].sort >= targetSort })
		if index < len(keys) && keys[index].sort == targetSort {
			for i := index; i < len(keys) && keys[i].sort == targetSort; i++ {
				if keys[i].norm == targetNorm {
					return candidate, i, nil
				}
			}
			return candidate, index, nil
		}
	}
	return 0, 0, ErrNotFound
}

func (d *Dictionary) keyEnd(block, index int, keys []keyEntry) (int64, error) {
	if index+1 < len(keys) {
		return keys[index+1].offset, nil
	}
	if block+1 < len(d.keyBlocks) {
		next, err := d.loadKeyBlock(block + 1)
		if err != nil {
			return 0, err
		}
		if len(next) > 0 {
			return next[0].offset, nil
		}
	}
	return d.totalRecords, nil
}

func (d *Dictionary) loadKeyBlock(index int) ([]keyEntry, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.keyCacheIndex == index {
		return d.keyCache, nil
	}
	if index < 0 || index >= len(d.keyBlocks) {
		return nil, ErrNotFound
	}
	info := d.keyBlocks[index]
	compressed, err := readAt(d.file, info.offset, int64(info.compSize))
	if err != nil {
		return nil, fmt.Errorf("read key block %d: %w", index, err)
	}
	raw, err := decompressBlock(compressed, int64(info.decompSize))
	if err != nil {
		return nil, fmt.Errorf("read key block %d: %w", index, err)
	}
	keys, err := d.parseKeys(raw, info.count)
	if err != nil {
		return nil, err
	}
	d.keyCacheIndex, d.keyCache = index, keys
	return keys, nil
}

func (d *Dictionary) parseKeys(data []byte, count uint64) ([]keyEntry, error) {
	keys := make([]keyEntry, 0, count)
	pos := 0
	for i := uint64(0); i < count; i++ {
		if pos+8 > len(data) {
			return nil, fmt.Errorf("mdict: truncated key block")
		}
		offset := int64(binary.BigEndian.Uint64(data[pos : pos+8]))
		pos += 8
		key, next, err := d.readTerminated(data, pos)
		if err != nil {
			return nil, err
		}
		pos = next
		keys = append(keys, keyEntry{offset: offset, key: key, norm: normalizeKey(key), sort: d.sortKey(key)})
	}
	return keys, nil
}

func (d *Dictionary) readTerminated(data []byte, pos int) (string, int, error) {
	switch d.encoding {
	case encodingUTF8:
		end := bytes.IndexByte(data[pos:], 0)
		if end < 0 {
			return "", 0, fmt.Errorf("mdict: unterminated key")
		}
		return string(data[pos : pos+end]), pos + end + 1, nil
	case encodingUTF16LE:
		for i := pos; i+1 < len(data); i += 2 {
			if data[i] == 0 && data[i+1] == 0 {
				key, err := d.encoding.decode(data[pos:i])
				return key, i + 2, err
			}
		}
		return "", 0, fmt.Errorf("mdict: unterminated UTF-16 key")
	default:
		return "", 0, ErrUnsupportedEncoding
	}
}

func (d *Dictionary) readRecord(start, end int64) ([]byte, error) {
	if start < 0 || end <= start || end > d.totalRecords {
		return nil, fmt.Errorf("mdict: invalid record range %d..%d", start, end)
	}
	first := sort.Search(len(d.recordBlocks), func(i int) bool {
		block := d.recordBlocks[i]
		return block.dataOffset+int64(block.decompSize) > start
	})
	if first == len(d.recordBlocks) {
		return nil, fmt.Errorf("mdict: record offset %d is outside the blocks", start)
	}
	out := make([]byte, 0, end-start)
	for i := first; i < len(d.recordBlocks) && start < end; i++ {
		block := d.recordBlocks[i]
		data, err := d.loadRecordBlock(i)
		if err != nil {
			return nil, err
		}
		blockStart := block.dataOffset
		blockEnd := blockStart + int64(len(data))
		if start < blockStart {
			start = blockStart
		}
		if end > blockEnd {
			out = append(out, data[start-blockStart:]...)
			start = blockEnd
			continue
		}
		out = append(out, data[start-blockStart:end-blockStart]...)
		start = end
	}
	if start != end {
		return nil, fmt.Errorf("mdict: record crosses missing data")
	}
	return out, nil
}

func (d *Dictionary) loadRecordBlock(index int) ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.recordCacheIndex == index {
		return d.recordCache, nil
	}
	if index < 0 || index >= len(d.recordBlocks) {
		return nil, fmt.Errorf("mdict: invalid record block %d", index)
	}
	info := d.recordBlocks[index]
	compressed, err := readAt(d.file, info.offset, int64(info.compSize))
	if err != nil {
		return nil, fmt.Errorf("read record block %d: %w", index, err)
	}
	raw, err := decompressBlock(compressed, int64(info.decompSize))
	if err != nil {
		return nil, fmt.Errorf("read record block %d: %w", index, err)
	}
	d.recordCacheIndex, d.recordCache = index, raw
	return raw, nil
}

func decompressBlock(compressed []byte, expected int64) ([]byte, error) {
	if len(compressed) < 8 {
		return nil, fmt.Errorf("block is too short")
	}
	blockType := binary.LittleEndian.Uint32(compressed[0:4])
	adler := binary.BigEndian.Uint32(compressed[4:8])
	var raw []byte
	var err error
	switch blockType {
	case 0:
		raw = compressed[8:]
	case 1:
		return nil, ErrUnsupportedCompression
	case 2:
		raw, err = inflate(compressed[8:], expected)
		if err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unknown compression type %d", blockType)
	}
	if int64(len(raw)) != expected {
		return nil, fmt.Errorf("block size %d, want %d", len(raw), expected)
	}
	if got := adler32.Checksum(raw); got != adler {
		return nil, fmt.Errorf("block checksum mismatch")
	}
	return raw, nil
}

func inflate(compressed []byte, expected int64) ([]byte, error) {
	if expected < 0 || expected > blockLimit {
		return nil, fmt.Errorf("invalid decompressed size %d", expected)
	}
	reader, err := zlib.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	raw, err := io.ReadAll(io.LimitReader(reader, expected+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > expected {
		return nil, fmt.Errorf("decompressed block is larger than %d", expected)
	}
	return raw, nil
}

func readAt(f *os.File, offset, size int64) ([]byte, error) {
	if offset < 0 || size < 0 || size > blockLimit {
		return nil, fmt.Errorf("invalid read range %d..%d", offset, size)
	}
	b := make([]byte, size)
	if size == 0 {
		return b, nil
	}
	_, err := io.ReadFull(io.NewSectionReader(f, offset, size), b)
	if err != nil {
		return nil, err
	}
	return b, nil
}

func decodeUTF16LE(b []byte) string {
	if len(b)%2 != 0 {
		b = b[:len(b)-1]
	}
	units := make([]uint16, len(b)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(b[i*2:])
	}
	text := string(utf16.Decode(units))
	text = strings.TrimPrefix(text, "\ufeff")
	return strings.TrimRight(text, "\x00")
}

func encrypted(value string) bool {
	value = strings.TrimSpace(strings.ToLower(value))
	return value != "" && value != "no" && value != "0"
}

func parseVersion(value string) (float64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, fmt.Errorf("mdict: dictionary has no engine version")
	}
	var version float64
	if _, err := fmt.Sscanf(value, "%f", &version); err != nil {
		return 0, fmt.Errorf("mdict: invalid engine version %q", value)
	}
	return version, nil
}

func normalizeKey(key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return ""
	}
	key = strings.ReplaceAll(key, "\u2019", "'")
	key = strings.ReplaceAll(key, "\u2018", "'")
	key = strings.ReplaceAll(key, "\u201c", "\"")
	key = strings.ReplaceAll(key, "\u201d", "\"")
	key = strings.Join(strings.Fields(key), " ")
	return strings.ToLower(key)
}

// sortKey mirrors the MDict StripKey sort when the header asks for it: case,
// spacing and punctuation do not affect the order of keys.
func (d *Dictionary) sortKey(key string) string {
	norm := normalizeKey(key)
	if !strings.EqualFold(strings.TrimSpace(d.header.StripKey), "Yes") {
		return norm
	}
	var b strings.Builder
	for _, r := range norm {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return norm
	}
	return b.String()
}
