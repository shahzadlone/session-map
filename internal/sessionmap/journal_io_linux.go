package sessionmap

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Walk the spelling actually supplied. Cleaning link/../file first would examine
// a different path. Hold the final directory fd throughout the read or publication.
func journalParent(path string) (*os.File, string, error) {
	dir, name := filepath.Split(path)
	if name == "" || name == "." || name == ".." {
		return nil, "", errors.New("expected an explicit journal filename")
	}
	root := "."
	if filepath.IsAbs(path) {
		root = "/"
	}
	const flags = syscall.O_RDONLY | syscall.O_DIRECTORY | syscall.O_NOFOLLOW | syscall.O_CLOEXEC
	fd, err := syscall.Open(root, flags, 0)
	if err != nil {
		return nil, "", err
	}
	for _, part := range strings.Split(dir, "/") {
		if part == "" || part == "." {
			continue
		}
		next, e := syscall.Openat(fd, part, flags, 0)
		syscall.Close(fd)
		if e != nil {
			return nil, "", &os.PathError{Op: "open journal directory", Path: dir, Err: e}
		}
		fd = next
	}
	return os.NewFile(uintptr(fd), dir), name, nil
}
func openJournalFile(path string) (*os.File, error) {
	dir, name, err := journalParent(path)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	fd, err := syscall.Openat(int(dir.Fd()), name, syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open journal", Path: path, Err: err}
	}
	f := os.NewFile(uintptr(fd), path)
	st, err := f.Stat()
	if err == nil && !st.Mode().IsRegular() {
		err = errors.New("journal must be a regular file")
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// Never pass an existing destination to a native importer. Write into a 0700
// staging directory on the target filesystem; publish the approved inode by
// no-replace hard link. /proc/self/fd pins both directory lookups on Linux.
func publishJournal(path string, write func(*os.File) error) error {
	parent, name, err := journalParent(path)
	if err != nil {
		return err
	}
	defer parent.Close()
	st, err := parent.Stat()
	if err != nil {
		return err
	}
	owner := st.Sys().(*syscall.Stat_t).Uid
	if (owner != uint32(os.Geteuid()) && owner != 0) || (st.Mode().Perm()&0022 != 0 && st.Mode()&os.ModeSticky == 0) {
		return errors.New("journal destination must be a trusted directory")
	}
	parentPath := fmt.Sprintf("/proc/self/fd/%d", parent.Fd())
	dir, err := os.MkdirTemp(parentPath, ".session-map-import-*")
	if err != nil {
		return err
	}
	defer os.Remove(dir)
	stage := filepath.Join(dir, "journal")
	f, err := os.OpenFile(stage, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer os.Remove(stage)
	err = write(f)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Link(stage, filepath.Join(parentPath, name)); err != nil {
		return err
	}
	if err = os.Remove(stage); err != nil {
		return err
	}
	if err = os.Remove(dir); err != nil {
		return err
	}
	return parent.Sync()
}
