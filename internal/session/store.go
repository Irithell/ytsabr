// Package session keeps the anonymous sessions that YouTube accepted.
package session

import (
	"encoding/json"
	stderrors "errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/Irithell/ytsabr/internal/errors"
)

// Limit is the maximum number of saved sessions.
const Limit = 3

// Store saves accepted visitor identifiers in a file that several processes can share.
type Store struct {
	mutex sync.Mutex
	path  string
	next  int
}

// Open returns the store of a file and creates its directory.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, errors.New(errors.FileIO, "%v", err)
	}
	s := &Store{path: path}
	_, err := s.read()
	return s, err
}

// Take returns a saved session that was not tried, or an empty string. Consecutive calls rotate the sessions.
func (s *Store) Take(tried []string) (string, error) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	sessions, err := s.read()
	if err != nil {
		return "", err
	}
	for range sessions {
		visitor := sessions[s.next%len(sessions)]
		s.next++
		if !slices.Contains(tried, visitor) {
			return visitor, nil
		}
	}
	return "", nil
}

// Keep saves an accepted session while there is space.
func (s *Store) Keep(visitor string) error {
	return s.update(func(sessions []string) []string {
		if len(sessions) >= Limit || slices.Contains(sessions, visitor) {
			return sessions
		}
		return append(sessions, visitor)
	})
}

// Discard removes a rejected session.
func (s *Store) Discard(visitor string) error {
	return s.update(func(sessions []string) []string {
		return slices.DeleteFunc(sessions, func(other string) bool { return other == visitor })
	})
}

// read loads the sessions. A missing file has none.
func (s *Store) read() (sessions []string, err error) {
	data, err := os.ReadFile(s.path)
	if stderrors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &sessions)
	}
	if err != nil {
		return nil, errors.New(errors.FileIO, "sessions file: %v", err)
	}
	return sessions, nil
}

// update changes the file under an exclusive lock and replaces it atomically.
func (s *Store) update(change func([]string) []string) error {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	// Most calls confirm a session that is already saved and need no lock.
	sessions, err := s.read()
	if err != nil {
		return err
	}
	if slices.Equal(change(slices.Clone(sessions)), sessions) {
		return nil
	}
	lock, err := os.OpenFile(s.path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return errors.New(errors.FileIO, "%v", err)
	}
	defer lock.Close()
	if err := lockFile(lock); err != nil {
		return errors.New(errors.FileIO, "sessions lock: %v", err)
	}
	if sessions, err = s.read(); err != nil {
		return err
	}
	data, err := json.Marshal(change(sessions))
	if err == nil {
		err = os.WriteFile(s.path+".tmp", data, 0o600)
	}
	if err == nil {
		err = os.Rename(s.path+".tmp", s.path)
	}
	if err != nil {
		return errors.New(errors.FileIO, "sessions file: %v", err)
	}
	return nil
}
