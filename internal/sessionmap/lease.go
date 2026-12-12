package sessionmap

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

var errThreadBusy = errors.New("this OMP conversation is already open through Session Map; focus its pane instead")

// One lock inode per native UUID across maps in the operator's state home.
// Do not unlink on release: another opener may already hold this inode. The
// kernel drops the lock after the last descriptor closes, including on crash.
func (s store) threadLease(id string) (*os.File, error) {
	return s.acquireThreadLease(id, true)
}

func (s store) acquireThreadLease(id string, inherit bool) (*os.File, error) {
	if err := s.checkPrivate(true); err != nil {
		return nil, err
	}
	flags := os.O_RDONLY | os.O_CREATE | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	path := filepath.Join(s.private, fmt.Sprintf("omp-%x.lock", sha256.Sum256([]byte(id))))
	f, err := os.OpenFile(path, flags, 0600)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err == nil && (!st.Mode().IsRegular() || !privateInfo(st)) {
		err = errors.New("refusing non-private session lease")
	}
	if err == nil {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	}
	if err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errThreadBusy
		}
		return nil, err
	}
	// Transfer leases retain the kernel's atomic close-on-exec flag.
	if !inherit {
		return f, nil
	}
	// This is the only intentional inherited FD. Keep the same foreground PID
	// for signals, PTY ownership, and OMP itself; no supervisor or PID file.
	if _, _, eno := syscall.Syscall(syscall.SYS_FCNTL, f.Fd(), syscall.F_SETFD, 0); eno != 0 {
		f.Close()
		return nil, eno
	}
	return f, nil
}
