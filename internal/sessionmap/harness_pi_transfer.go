package sessionmap

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/shahzadlone/session-map/internal/nativepiharness"
)

func piSize(f *os.File, overhead int64) error {
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if st.Size() <= overhead || st.Size()-overhead > piFileLimit {
		return errors.New("Pi journal must be nonempty and no larger than 1 GiB")
	}
	return nil
}

// Validate exactly the bytes mirrored to the destination. Bound reads even
// if a direct Pi writer continues appending; never open a referenced path.
func piSnapshot(src *os.File, mirror io.Writer, expected threadInfo) error {
	start, err := src.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	before, err := src.Stat()
	if err != nil {
		return err
	}
	n := before.Size() - start
	if n <= 0 || n > piFileLimit {
		return errors.New("invalid Pi journal size")
	}
	bounded := &io.LimitedReader{R: src, N: n + 1}
	var input io.Reader = bounded
	if mirror != nil {
		input = io.TeeReader(bounded, mirror)
	}
	r := bufio.NewReaderSize(input, piHeaderLimit)
	info, v, err := piHeader(r, expected.Path)
	if err != nil {
		return err
	}
	if !nativepiharness.Selected(expected.ID, info.ID, expected.CWD, info.CWD) {
		return errors.New("Pi session UUID or cwd differs from the selection")
	}
	if err = piEntries(r, v); err != nil {
		return err
	}
	after, err := src.Stat()
	if err != nil {
		return err
	}
	if bounded.N != 1 || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		return errors.New("Pi journal changed while reading; quiesce writers and retry")
	}
	return nil
}

func piCopy(src, dst *os.File, expected threadInfo) ([sha256.Size]byte, error) {
	var digest [sha256.Size]byte
	h := sha256.New()
	err := piSnapshot(src, io.MultiWriter(dst, h), expected)
	if err == nil {
		h.Sum(digest[:0])
	}
	return digest, err
}

func (a piAdapter) transfer(args []string, out io.Writer) error {
	switch nativepiharness.Request(args) {
	case nativepiharness.Pack:
		return a.packPi(args[1], args[2], out)
	case nativepiharness.Unpack:
		return a.unpackPi(args[1], args[2], args[3], args[4], out)
	default:
		return errors.New("usage: harness pi pack JOURNAL.jsonl NEW_BUNDLE | harness pi unpack BUNDLE UUID CHECKOUT NEW_JOURNAL.jsonl")
	}
}

func (a piAdapter) packPi(src, dest string, out io.Writer) error {
	dest, err := piExplicitPath(dest)
	if err != nil {
		return err
	}
	abs, err := piJournalPath(src)
	if err != nil {
		return err
	}
	f, err := openJournalFile(abs)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := piSize(f, 0); err != nil {
		return err
	}
	info, _, err := piHeader(bufio.NewReaderSize(f, piHeaderLimit), abs)
	if err != nil {
		return err
	}
	lease, err := a.harnessLease("pi", info.ID)
	if err != nil {
		return err
	}
	defer lease.Close()
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	err = publishJournal(dest, func(stage *os.File) error {
		if _, err := io.WriteString(stage, nativepiharness.Prefix()); err != nil {
			return err
		}
		if _, err := stage.Seek(sha256.Size, io.SeekCurrent); err != nil {
			return err
		}
		digest, err := piCopy(f, stage, info)
		if err != nil {
			return err
		}
		_, err = stage.WriteAt(digest[:], int64(len(nativepiharness.Prefix())))
		return err
	})
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(struct {
		ID      string `json:"id"`
		CWD     string `json:"cwd"`
		Archive string `json:"archive"`
	}{info.ID, info.CWD, dest})
}

func (a piAdapter) unpackPi(src, id, cwd, dest string, out io.Writer) error {
	if !piUUID(id) {
		return errors.New("expected a complete Pi UUID for import")
	}
	src, err := piExplicitPath(src)
	if err != nil {
		return err
	}
	dir, err := threadCWD(cwd)
	if err != nil {
		return err
	}
	abs, err := piJournalPath(dest)
	if err != nil {
		return err
	}
	f, err := openJournalFile(src)
	if err != nil {
		return err
	}
	defer f.Close()
	prefix := nativepiharness.Prefix()
	if err := piSize(f, int64(len(prefix)+sha256.Size)); err != nil {
		return err
	}
	magic := make([]byte, len(prefix))
	if _, err := io.ReadFull(f, magic); err != nil || string(magic) != prefix {
		return errors.New("not a Session Map Pi v1 bundle")
	}
	var expected [sha256.Size]byte
	if _, err = io.ReadFull(f, expected[:]); err != nil {
		return err
	}
	lease, err := a.harnessLease("pi", id)
	if err != nil {
		return err
	}
	defer lease.Close()
	info := threadInfo{ID: id, CWD: dir, Path: abs}
	err = publishJournal(abs, func(stage *os.File) error {
		actual, err := piCopy(f, stage, info)
		if err != nil {
			return err
		}
		if !nativepiharness.Integrity(expected[:], actual[:]) {
			return errors.New("Pi journal digest mismatch; nothing imported")
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("unpacking Pi journal to %q: %w", filepath.Base(abs), err)
	}
	return json.NewEncoder(out).Encode(info)
}
