//go:build !linux

package engine

import "os"

// memoryFile is a temporary file, because this system has no files in memory that ffmpeg can open.
type memoryFile struct {
	path string
}

// newMemoryFile creates an empty temporary file.
func newMemoryFile() (*memoryFile, error) {
	file, err := os.CreateTemp("", "ytsabr-*")
	if err != nil {
		return nil, err
	}
	return &memoryFile{file.Name()}, file.Close()
}

// close removes the file.
func (m *memoryFile) close() { os.Remove(m.path) }
