package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// maxSeen bounds the state file. Feeds carry far fewer items than this,
// so anything older has long since dropped off the feed.
const maxSeen = 1000

// State is the set of item IDs already delivered, oldest first.
type State struct {
	path string
	Seen []string `json:"seen"`
	set  map[string]bool
}

// LoadState reads the state file. exists is false when there is no file yet
// (first run), so the caller can seed instead of posting the whole backlog.
func LoadState(path string) (s *State, exists bool, err error) {
	s = &State{path: path, set: map[string]bool{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if err := json.Unmarshal(b, s); err != nil {
		return nil, true, err
	}
	for _, id := range s.Seen {
		s.set[id] = true
	}
	return s, true, nil
}

func (s *State) Has(id string) bool { return s.set[id] }

func (s *State) Add(id string) {
	if s.set[id] {
		return
	}
	s.set[id] = true
	s.Seen = append(s.Seen, id)
	if over := len(s.Seen) - maxSeen; over > 0 {
		for _, old := range s.Seen[:over] {
			delete(s.set, old)
		}
		s.Seen = append([]string(nil), s.Seen[over:]...)
	}
}

// Save writes atomically (temp file + rename) so a crash never leaves a torn file.
func (s *State) Save() error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path)
}
