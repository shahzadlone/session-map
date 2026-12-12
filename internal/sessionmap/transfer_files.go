package sessionmap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

type transferReader struct {
	ctx context.Context
	f   *os.File
}

func (r transferReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.f.Read(p)
}

func transferRegular(path string) (*os.File, os.FileInfo, error) {
	f, e := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return nil, nil, e
	}
	st, e := f.Stat()
	if e == nil && !st.Mode().IsRegular() {
		e = errors.New("expected a regular transfer input")
	}
	if e != nil {
		f.Close()
		return nil, nil, e
	}
	return f, st, nil
}

// Bay deliberately rejects /proc/self/fd/N leaf symlinks. Give it a real,
// private tmpfs file through an inherited directory instead of copying the
// key onto a potentially persistent staging volume or passing key bytes.
func (x *coldTransfer) pinKey() error {
	f, st, e := transferRegular(x.keyFile)
	if e != nil {
		return errors.New("cannot open selected operator key file")
	}
	defer f.Close()
	if st.Mode().Perm()&0077 != 0 || st.Size() != 32 || st.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
		return errors.New("key must be an operator-owned, private, 32-byte regular file")
	}
	var key [33]byte
	defer clear(key[:])
	n, e := io.ReadFull(f, key[:])
	if e != io.ErrUnexpectedEOF || n != 32 {
		return errors.New("cannot read exact operator key")
	}
	var fs syscall.Statfs_t
	if syscall.Statfs("/dev/shm", &fs) != nil || fs.Type != 0x01021994 {
		return errors.New("private tmpfs key staging requires /dev/shm")
	}
	x.keyDir, e = os.MkdirTemp("/dev/shm", "smap-transfer-*")
	if e != nil {
		return e
	}
	x.keyFD, e = os.Open(x.keyDir)
	if e != nil {
		return e
	}
	x.keyHash = sha256.Sum256(key[:32])
	return os.WriteFile(filepath.Join(x.keyDir, "key"), key[:32], 0600)
}

// Snapshot ciphertext once. Holding an fd alone is insufficient: concurrent
// in-place writes could otherwise replace the bytes between verify and import.
func (x *coldTransfer) pinArchive() error {
	f, st, e := transferRegular(x.plan.Archive)
	if e != nil {
		return e
	}
	defer f.Close()
	if st.Size() <= 0 || st.Size() > 257<<30 {
		return errors.New("invalid encrypted archive size")
	}
	x.stage, e = os.MkdirTemp("", "smap-ciphertext-*")
	if e != nil {
		return e
	}
	x.copyPath = filepath.Join(x.stage, "archive")
	w, e := os.OpenFile(x.copyPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	h := sha256.New()
	_, e = io.CopyN(io.MultiWriter(w, h), transferReader{x.ctx, f}, st.Size())
	if e == nil {
		var tail [1]byte
		if n, end := f.Read(tail[:]); n != 0 || end != io.EOF {
			e = errors.New("archive grew while being read")
		}
	}
	ce := w.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	x.plan.ArchiveDigest = hex.EncodeToString(h.Sum(nil))
	return nil
}

func transferPath(name string) (string, error) {
	p, e := filepath.Abs(name)
	if e != nil {
		return "", e
	}
	d, e := filepath.EvalSymlinks(filepath.Dir(p))
	if e != nil {
		return "", e
	}
	return filepath.Join(d, filepath.Base(p)), nil
}

// Pin the reviewed destination directory for Bay publication and new map
// publication, even if an ancestor is renamed while the operation runs.
func (x *coldTransfer) destination(path string) error {
	var e error
	x.destFD, e = os.Open(filepath.Dir(path))
	if e != nil {
		return e
	}
	st, e := x.destFD.Stat()
	if e != nil {
		return e
	}
	if !st.IsDir() {
		return errors.New("destination parent is not a directory")
	}
	stat := st.Sys().(*syscall.Stat_t)
	x.plan.DestinationDirectory = fmt.Sprintf("%d:%d", stat.Dev, stat.Ino)
	x.destName = filepath.Base(path)
	x.fdPath = fmt.Sprintf("/proc/self/fd/%d/%s", x.destFD.Fd(), x.destName)
	return transferUnused(x.fdPath)
}
func transferUnused(path string) error {
	_, e := os.Lstat(path)
	if errors.Is(e, os.ErrNotExist) {
		return nil
	}
	if e == nil {
		return errors.New("selected destination already exists; nothing will be replaced")
	}
	return e
}
func (x *coldTransfer) close() {
	if x.destFD != nil {
		x.destFD.Close()
	}
	if x.keyFD != nil {
		x.keyFD.Close()
	}
	if x.stage != "" {
		os.RemoveAll(x.stage)
	}
	if x.keyDir != "" {
		os.RemoveAll(x.keyDir)
	}
}
