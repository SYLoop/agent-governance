package inventory

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Sighting is the first toolset hash recorded for one MCP server, plus the
// hash from the latest observation. The baseline hash is not replaced when a
// later tool list differs, so a rug pull stays visible until the tools match
// the first sighting again.
type Sighting struct {
	FamilyID     string    `json:"family_id"`
	Name         string    `json:"name"`
	Transport    string    `json:"transport"`
	CommandOrURL string    `json:"command_or_url"`
	BaselineHash string    `json:"baseline_hash"`
	LatestHash   string    `json:"latest_hash"`
	FirstSeenAt  time.Time `json:"first_seen_at"`
	LastSeenAt   time.Time `json:"last_seen_at"`
}

// Store remembers toolset sightings between scans. Get reports ok=false when
// the server has never been seen.
type Store interface {
	Get(familyID, name, transport, commandOrURL string) (Sighting, bool, error)
	Put(Sighting) error
}

type memoryStore struct {
	mu   sync.Mutex
	seen map[string]Sighting
}

// NewMemoryStore returns an in-memory sighting store.
func NewMemoryStore() Store {
	return &memoryStore{seen: map[string]Sighting{}}
}

func (s *memoryStore) Get(familyID, name, transport, commandOrURL string) (Sighting, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.seen[sightingKey(familyID, name, transport, commandOrURL)]
	return item, ok, nil
}

func (s *memoryStore) Put(item Sighting) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen[sightingKey(item.FamilyID, item.Name, item.Transport, item.CommandOrURL)] = item
	return nil
}

// FileStore is a JSON sighting file. OpenFileStore loads it, and Put rewrites
// it. A missing file starts empty.
type FileStore struct {
	path string
	mu   sync.Mutex
	seen map[string]Sighting
}

type sightingFile struct {
	Sightings []Sighting `json:"sightings"`
}

// OpenFileStore loads sightings from path. The file is created on the first Put.
func OpenFileStore(path string) (*FileStore, error) {
	store := &FileStore{path: path, seen: map[string]Sighting{}}
	body, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return store, nil
	}
	var disk sightingFile
	if err := json.Unmarshal(body, &disk); err != nil {
		return nil, err
	}
	for _, item := range disk.Sightings {
		store.seen[sightingKey(item.FamilyID, item.Name, item.Transport, item.CommandOrURL)] = item
	}
	return store, nil
}

func (s *FileStore) Get(familyID, name, transport, commandOrURL string) (Sighting, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.seen[sightingKey(familyID, name, transport, commandOrURL)]
	return item, ok, nil
}

func (s *FileStore) Put(item Sighting) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen[sightingKey(item.FamilyID, item.Name, item.Transport, item.CommandOrURL)] = item
	return s.flush()
}

func (s *FileStore) flush() error {
	items := make([]Sighting, 0, len(s.seen))
	for _, item := range s.seen {
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool {
		return sightingKey(items[i].FamilyID, items[i].Name, items[i].Transport, items[i].CommandOrURL) <
			sightingKey(items[j].FamilyID, items[j].Name, items[j].Transport, items[j].CommandOrURL)
	})
	body, err := json.MarshalIndent(sightingFile{Sightings: items}, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), "sightings-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	_, writeErr := tmp.Write(body)
	closeErr := tmp.Close()
	if writeErr != nil {
		_ = os.Remove(tmpName)
		return writeErr
	}
	if closeErr != nil {
		_ = os.Remove(tmpName)
		return closeErr
	}
	return os.Rename(tmpName, s.path)
}

func sightingKey(familyID, name, transport, commandOrURL string) string {
	return strings.Join([]string{familyID, name, transport, commandOrURL}, "\x00")
}
