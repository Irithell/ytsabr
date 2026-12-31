package engine

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// memoryFile is an anonymous file in memory. ffmpeg opens it by its path, because both processes have the same user.
type memoryFile struct {
	file *os.File
	path string
}

// newMemoryFile creates an empty file in memory.
func newMemoryFile() (*memoryFile, error) {
	descriptor, err := unix.MemfdCreate("ytsabr", unix.MFD_CLOEXEC)
	if err != nil {
		return nil, err
	}
	return &memoryFile{os.NewFile(uintptr(descriptor), "ytsabr"), fmt.Sprintf("/proc/%d/fd/%d", os.Getpid(), descriptor)}, nil
}

// close releases the memory.
func (m *memoryFile) close() { m.file.Close() }
