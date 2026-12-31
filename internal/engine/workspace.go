package engine

import (
	"os"
	"path/filepath"

	"github.com/Irithell/ytsabr/internal/errors"
)

// workspace holds the working files of a download, in a directory or in memory.
type workspace struct {
	directory string
	inMemory  bool
	files     map[string]*memoryFile
}

// path returns the path of a working file. A file in memory is created by its first use.
func (w *workspace) path(name string) (string, error) {
	if !w.inMemory {
		return filepath.Join(w.directory, name), nil
	}
	file := w.files[name]
	if file == nil {
		var err error
		if file, err = newMemoryFile(); err != nil {
			return "", errors.New(errors.FileIO, "file in memory: %v", err)
		}
		if w.files == nil {
			w.files = map[string]*memoryFile{}
		}
		w.files[name] = file
	}
	return file.path, nil
}

// remove deletes a working file and releases its memory.
func (w *workspace) remove(name string) {
	if file := w.files[name]; file != nil {
		file.close()
		delete(w.files, name)
	}
}

// close releases every file in memory.
func (w *workspace) close() {
	for name := range w.files {
		w.remove(name)
	}
}

// existing reports whether a path is a regular file with content.
func existing(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}
