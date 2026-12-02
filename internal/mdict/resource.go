package mdict

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// ResourceSet finds assets in the companion MDD files of an MDX dictionary.
// Resource names are matched case-insensitively, with or without a leading
// backslash, and in the conventional css, fonts, images and scripts folders.
type ResourceSet struct {
	mdxPath  string
	mdx      *Dictionary
	mddPaths []string

	mu      sync.Mutex
	opened  map[string]*Dictionary
	failed  map[string]error
}

var resourceSets struct {
	sync.Mutex
	items map[string]*ResourceSet
}

func init() {
	resourceSets.items = make(map[string]*ResourceSet)
}

// OpenResourceSet returns the resource set for an MDX path. It validates the
// MDX file but delays opening companion MDD files until a lookup needs them.
func OpenResourceSet(mdxPath string) (*ResourceSet, error) {
	abs, err := filepath.Abs(mdxPath)
	if err != nil {
		return nil, fmt.Errorf("resolve dictionary path: %w", err)
	}
	_, err = os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("open dictionary %s: %w", filepath.Base(abs), err)
	}
	resourceSets.Lock()
	defer resourceSets.Unlock()
	if cached, ok := resourceSets.items[abs]; ok {
		return cached, nil
	}
	mdx, err := Open(abs)
	if err != nil {
		return nil, err
	}
	set := &ResourceSet{
		mdxPath: abs,
		mdx:     mdx,
		mddPaths: companionMDDs(abs),
		opened:   make(map[string]*Dictionary),
		failed:   make(map[string]error),
	}
	resourceSets.items[abs] = set
	return set, nil
}

// Dictionary returns the MDX dictionary of the set.
func (s *ResourceSet) Dictionary() *Dictionary { return s.mdx }

// LookupResource finds a resource by its URL path. It returns the bytes, the
// actual MDD key, and whether any companion file has the resource.
func (s *ResourceSet) LookupResource(name string) ([]byte, string, bool, error) {
	candidates := resourceKeys(name)
	if len(candidates) == 0 {
		return nil, "", false, nil
	}
	var lastErr error
	for _, path := range s.mddPaths {
		dict, err := s.openMDD(path)
		if err != nil {
			lastErr = err
			continue
		}
		for _, candidate := range candidates {
			data, key, err := dict.LookupResource(candidate)
			if errors.Is(err, ErrNotFound) {
				continue
			}
			if err != nil {
				lastErr = err
				continue
			}
			return data, key, true, nil
		}
	}
	return nil, "", false, lastErr
}

func (s *ResourceSet) openMDD(path string) (*Dictionary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if dict := s.opened[path]; dict != nil {
		return dict, nil
	}
	if err := s.failed[path]; err != nil {
		return nil, err
	}
	dict, err := Open(path)
	if err != nil {
		s.failed[path] = err
		return nil, err
	}
	s.opened[path] = dict
	return dict, nil
}

func companionMDDs(mdxPath string) []string {
	ext := filepath.Ext(mdxPath)
	base := strings.TrimSuffix(mdxPath, ext)
	var paths []string
	if info, err := os.Stat(base + ".mdd"); err == nil && !info.IsDir() {
		paths = append(paths, base+".mdd")
	}
	matches, _ := filepath.Glob(base + ".*.mdd")
	sort.SliceStable(matches, func(i, j int) bool {
		return volumeNumber(matches[i]) < volumeNumber(matches[j])
	})
	paths = append(paths, matches...)
	return paths
}

func volumeNumber(path string) int {
	name := filepath.Base(path)
	ext := filepath.Ext(name)
	name = strings.TrimSuffix(name, ext)
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		if n, err := strconv.Atoi(name[i+1:]); err == nil {
			return n
		}
	}
	return 0
}

func resourceKeys(name string) []string {
	name = strings.TrimSpace(name)
	name = strings.ReplaceAll(name, "/", `\`)
	name = strings.TrimLeft(name, `\`)
	if name == "" {
		return nil
	}
	keys := []string{`\` + name}
	if !strings.Contains(name, `\`) {
		for _, dir := range []string{"images", "css", "fonts", "scripts"} {
			keys = append(keys, `\`+dir+`\`+name)
		}
	}
	out := keys[:0]
	seen := make(map[string]bool, len(keys))
	for _, key := range keys {
		norm := strings.ToLower(key)
		if !seen[norm] {
			seen[norm] = true
			out = append(out, key)
		}
	}
	return out
}
