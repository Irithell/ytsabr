package session

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// TestStore checks rotation, the size limit and removal, seen by a second store of the same file.
func TestStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "sessions.json")
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, visitor := range []string{"a", "a", "b", "c", "d"} {
		if err := first.Keep(visitor); err != nil {
			t.Fatal(err)
		}
	}
	second, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	var taken []string
	for range 4 {
		visitor, err := second.Take(nil)
		if err != nil {
			t.Fatal(err)
		}
		taken = append(taken, visitor)
	}
	if fmt.Sprint(taken) != "[a b c a]" {
		t.Errorf("rotation = %v", taken)
	}
	if err := second.Discard("a"); err != nil {
		t.Fatal(err)
	}
	if visitor, err := first.Take([]string{"b", "c"}); visitor != "" || err != nil {
		t.Errorf("take = %q, %v; want no session", visitor, err)
	}
}

// TestStoreConcurrent checks that simultaneous stores do not lose or corrupt sessions.
func TestStoreConcurrent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	var group sync.WaitGroup
	for index := range Limit {
		group.Go(func() {
			store, err := Open(path)
			if err == nil {
				err = store.Keep(fmt.Sprint(index))
			}
			if err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if sessions, err := store.read(); len(sessions) != Limit || err != nil {
		t.Errorf("sessions = %v, %v", sessions, err)
	}
}

// TestOpenInvalid checks that a damaged file is reported and not replaced.
func TestOpenInvalid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err == nil {
		t.Error("damaged file was accepted")
	}
}
