package mdict

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const indexIdle = 90 * time.Second

// Book identifies one original MDX file. Only its path and display name persist.
type Book struct {
	ID    string `json:"-"`
	Title string `json:"title"`
	Path  string `json:"path"`
}

func (b Book) DisplayName() string {
	switch {
	case strings.HasPrefix(b.Title, "OALDPEX En-Cn 精装版反查"):
		return "牛津高阶 · 汉英反查"
	case strings.HasPrefix(b.Title, "OALDPEX En-Cn 精装版"):
		return "牛津高阶英汉双解词典"
	case strings.HasPrefix(b.Title, "日汉双解学习词典"):
		return "日汉双解学习词典"
	case strings.HasPrefix(b.Title, "朗氏德汉双解大词典"):
		return "朗氏德汉双解大词典"
	default:
		return b.Title
	}
}

type Library struct {
	mu    sync.Mutex
	path  string
	books []*bookReader
}

type bookReader struct {
	book Book

	mu       sync.Mutex
	retired  bool
	source   *Archive
	volumes  []string
	archives map[string]*Archive
	timer    *time.Timer
	deadline time.Time
}

func OpenLibrary(path string) (*Library, error) {
	lib := &Library{path: path}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return lib, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read dictionary paths: %w", err)
	}
	var books []Book
	if err := json.Unmarshal(data, &books); err != nil {
		return nil, fmt.Errorf("decode dictionary paths: %w", err)
	}
	for _, book := range books {
		book.ID = bookID(book.Path)
		lib.books = append(lib.books, &bookReader{book: book})
	}
	return lib, nil
}

func bookID(path string) string {
	sum := sha256.Sum256([]byte(path))
	return hex.EncodeToString(sum[:12])
}

func (s *Library) Books() []Book {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	books := make([]Book, 0, len(s.books))
	for _, reader := range s.books {
		books = append(books, reader.book)
	}
	return books
}

func (s *Library) Add(ctx context.Context, path string) error {
	if !strings.EqualFold(filepath.Ext(path), ".mdx") {
		return ErrFormat
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolve dictionary path: %w", err)
	}
	source, err := Open(ctx, path, false)
	if err != nil {
		return err
	}
	defer source.Close()
	title := source.Title()
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	id := bookID(path)
	reader := &bookReader{book: Book{ID: id, Title: title, Path: path}}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	next := slices.Clone(s.books)
	index := slices.IndexFunc(next, func(b *bookReader) bool { return b.book.ID == id })
	if index == -1 {
		next = append(next, reader)
	} else {
		next[index] = reader
	}
	if err := s.save(next); err != nil {
		return err
	}
	if index != -1 {
		s.books[index].retire()
	}
	s.books = next
	return nil
}

func (s *Library) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	index := slices.IndexFunc(s.books, func(b *bookReader) bool { return b.book.ID == id })
	if index == -1 {
		return nil
	}
	next := slices.Delete(slices.Clone(s.books), index, index+1)
	if err := s.save(next); err != nil {
		return err
	}
	s.books[index].retire()
	s.books = next
	return nil
}

func (s *Library) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, reader := range s.books {
		reader.retire()
	}
}

func (s *Library) save(readers []*bookReader) error {
	books := make([]Book, 0, len(readers))
	for _, reader := range readers {
		books = append(books, reader.book)
	}
	file, err := os.CreateTemp(filepath.Dir(s.path), ".mdict-paths-*")
	if err != nil {
		return fmt.Errorf("create dictionary path list: %w", err)
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(books)
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		return fmt.Errorf("write dictionary paths: %w", errors.Join(err, closeErr))
	}
	if err := os.Rename(file.Name(), s.path); err != nil {
		return fmt.Errorf("save dictionary paths: %w", err)
	}
	return nil
}

func (s *Library) reader(id string) *bookReader {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, book := range s.books {
		if book.book.ID == id {
			return book
		}
	}
	return nil
}

// Articles reads matching records from the selected book only.
func (s *Library) Articles(ctx context.Context, id, word string) ([]string, error) {
	b := s.reader(id)
	if b == nil {
		return nil, os.ErrNotExist
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.retired {
		return nil, os.ErrNotExist
	}
	if b.source == nil {
		source, err := Open(ctx, b.book.Path, false)
		if err != nil {
			return nil, err
		}
		b.source = source
	}
	defer b.touch()
	return b.source.articles(ctx, word)
}

func (b *bookReader) retire() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.retired = true
	b.closeArchives()
}

func (b *bookReader) touch() {
	b.deadline = time.Now().Add(indexIdle)
	if b.timer == nil {
		b.timer = time.AfterFunc(indexIdle, b.expire)
	} else {
		b.timer.Reset(indexIdle)
	}
}

func (b *bookReader) expire() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.timer != nil && !time.Now().Before(b.deadline) {
		b.closeArchives()
	}
}

func (b *bookReader) closeArchives() {
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	if b.source != nil {
		b.source.Close()
		b.source = nil
	}
	for _, archive := range b.archives {
		archive.Close()
	}
	b.archives, b.volumes = nil, nil
}

func (b *bookReader) asset(ctx context.Context, name string) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.retired {
		return nil, os.ErrNotExist
	}
	if b.archives == nil {
		b.archives = make(map[string]*Archive)
		b.volumes = resourceVolumes(b.book.Path)
	}
	defer b.touch()
	for range 16 {
		data, err := b.readAsset(ctx, name)
		if err != nil {
			return nil, err
		}
		if !bytes.HasPrefix(data, []byte("@\x00@\x00@\x00L\x00I\x00N\x00K\x00=\x00")) {
			return data, nil
		}
		target, err := decode(data[16:], true)
		if err != nil {
			return nil, err
		}
		name = strings.TrimSpace(target)
	}
	return nil, fmt.Errorf("%w: resource redirect loop", ErrFormat)
}

func (b *bookReader) readAsset(ctx context.Context, name string) ([]byte, error) {
	var readErr error
	for _, path := range b.volumes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		archive := b.archives[path]
		if archive == nil {
			var err error
			archive, err = Open(ctx, path, true)
			if err != nil {
				readErr = errors.Join(readErr, err)
				continue
			}
			b.archives[path] = archive
		}
		data, err := archive.asset(name)
		if err == nil {
			return data, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			readErr = errors.Join(readErr, err)
		}
	}
	if readErr != nil {
		return nil, readErr
	}
	return nil, os.ErrNotExist
}

func resourceVolumes(mdxPath string) []string {
	stem := strings.ToLower(strings.TrimSuffix(filepath.Base(mdxPath), filepath.Ext(mdxPath)))
	dir := filepath.Dir(mdxPath)
	items, _ := os.ReadDir(dir)
	var volumes []string
	for _, item := range items {
		if item.IsDir() {
			continue
		}
		name, ok := strings.CutSuffix(strings.ToLower(item.Name()), ".mdd")
		if !ok {
			continue
		}
		number, numbered := strings.CutPrefix(name, stem+".")
		if name == stem {
			volumes = append([]string{filepath.Join(dir, item.Name())}, volumes...)
		} else if numbered && number != "" && strings.Trim(number, "0123456789") == "" {
			volumes = append(volumes, filepath.Join(dir, item.Name()))
		}
	}
	return volumes
}

func (b *bookReader) sidecar(name string) (*os.File, error) {
	root, err := os.OpenRoot(filepath.Dir(b.book.Path))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	file, err := root.Open(filepath.FromSlash(name))
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		file.Close()
		return nil, os.ErrNotExist
	}
	return file, nil
}

func readAssetText(r io.Reader) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r, maxBlock+1))
}
