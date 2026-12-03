package mdict

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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
	mu     sync.Mutex
	path   string
	closed bool
	books  []*bookReader
}

type bookReader struct {
	book Book

	mu                    sync.Mutex
	retired               bool
	source                *Archive
	volumes               []string
	archives              map[string]*Archive
	indexIdle, assetsIdle idleTimer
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

func (s *Library) HasBooks() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.books) != 0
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
	title := source.Title()
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	id := bookID(path)
	reader := &bookReader{book: Book{ID: id, Title: title, Path: path}, source: source}
	if err := s.update(ctx, id, reader); err != nil {
		source.Close()
		return err
	}
	return nil
}

func (s *Library) Remove(id string) error {
	return s.update(context.Background(), id, nil)
}

func (s *Library) update(ctx context.Context, id string, replacement *bookReader) error {
	var retired *bookReader
	s.mu.Lock()
	defer func() {
		s.mu.Unlock()
		// Readers of other books need not wait for an in-flight lookup to finish.
		if retired != nil {
			retired.retire()
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.closed {
		return os.ErrClosed
	}
	index := slices.IndexFunc(s.books, func(b *bookReader) bool { return b.book.ID == id })
	next := slices.Clone(s.books)
	switch {
	case index < 0 && replacement == nil:
		return nil
	case index < 0:
		next = append(next, replacement)
	case replacement == nil:
		next = slices.Delete(next, index, index+1)
	default:
		next[index] = replacement
	}
	if err := s.save(next); err != nil {
		return err
	}
	if index >= 0 {
		retired = s.books[index]
	}
	if replacement != nil {
		// The validation scan already built the exact index needed for lookup.
		replacement.mu.Lock()
		replacement.indexIdle.touch(&replacement.mu, replacement.closeSource)
		replacement.mu.Unlock()
	}
	s.books = next
	return nil
}

func (s *Library) Close() {
	s.mu.Lock()
	readers := s.books
	s.books = nil
	s.closed = true
	s.mu.Unlock()
	for _, reader := range readers {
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
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if b.source == nil {
		source, err := Open(ctx, b.book.Path, false)
		if err != nil {
			return nil, err
		}
		b.source = source
	}
	defer b.indexIdle.touch(&b.mu, b.closeSource)
	return b.source.articles(ctx, word)
}

func (b *bookReader) retire() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.retired = true
	b.indexIdle.stop()
	b.assetsIdle.stop()
	b.closeSource()
	b.closeAssets()
}

type idleTimer struct {
	timer    *time.Timer
	deadline time.Time
}

// The caller holds mu. A callback already queued before Reset must respect
// the new deadline when it acquires the lock.
func (t *idleTimer) touch(mu *sync.Mutex, release func()) {
	t.deadline = time.Now().Add(indexIdle)
	if t.timer != nil {
		t.timer.Reset(indexIdle)
		return
	}
	t.timer = time.AfterFunc(indexIdle, func() {
		mu.Lock()
		defer mu.Unlock()
		if t.timer != nil && !time.Now().Before(t.deadline) {
			release()
			t.timer = nil
		}
	})
}

func (t *idleTimer) stop() {
	if t.timer != nil {
		t.timer.Stop()
		t.timer = nil
	}
}

func (b *bookReader) closeSource() {
	if b.source != nil {
		b.source.Close()
		b.source = nil
	}
}

func (b *bookReader) closeAssets() {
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
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if b.archives == nil {
		b.archives = make(map[string]*Archive)
		b.volumes = resourceVolumes(b.book.Path)
	}
	defer b.assetsIdle.touch(&b.mu, b.closeAssets)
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
		data, err := archive.asset(ctx, name)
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
