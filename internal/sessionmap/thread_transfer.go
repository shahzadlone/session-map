package sessionmap

import (
	"archive/tar"
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/shahzadlone/session-map/internal/nativethread"
)

// One transfer owns its fds and codec buffers. Vive orders effects, checks
// archive completeness and identity, and decides when to publish or import.
// There is deliberately no binding or launch effect on this capability.
type threadTransfer struct {
	store
	out      io.Writer
	expected string
	archive  string
	source   string
	checkout string

	lease, file    *os.File
	stage, staged  string
	omp, dir, dest string
	journal        threadInfo
	nativePath     journalOutput
	tar            *tar.Reader
	member         *tar.Header
	reader         *bufio.Reader
	inventory      nativethread.Inventory
	missing        []string
}

func (t *threadTransfer) run(verb int) error {
	defer func() {
		if t.file != nil {
			t.file.Close()
		}
		if t.stage != "" {
			os.RemoveAll(t.stage)
		}
		if t.lease != nil {
			t.lease.Close()
		}
	}()
	return nativethread.Drive(verb, t.effect)
}

func (t *threadTransfer) effect(op string, arg uint64) (uint64, error) {
	var err error
	switch op {
	case "selected header":
		t.journal, err = readThreadHeader(t.source)
		t.expected = t.journal.ID
	case "acquire lease":
		t.lease, err = t.acquireThreadLease(t.expected, false)
	case "resolve omp":
		t.omp, err = threadOMP()
	case "probe destination":
		t.dest, err = filepath.Abs(t.archive)
		if err != nil {
			return 0, err
		}
		_, err = os.Lstat(t.dest)
		if errors.Is(err, os.ErrNotExist) {
			return 1, nil
		}
		return 2, err
	case "refuse existing archive":
		return 0, fmt.Errorf("archive already exists: %q", t.dest)
	case "create private stage":
		t.stage, err = os.MkdirTemp(filepath.Dir(t.dest), ".thread-pack-*")
		t.staged = filepath.Join(t.stage, "session.tar")
	case "omp pack":
		// OMP needs the actual source pathname to locate adjacent artifacts.
		cmd := exec.Command(t.omp, "session", "pack", t.journal.Path, t.staged)
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return 0, fmt.Errorf("OMP pack: %w", err)
		}
	case "open staged archive":
		t.file, err = threadFile(t.staged)
	case "protect staged archive":
		err = t.file.Chmod(0600)
	case "link without replacement":
		if err := os.Link(t.staged, t.dest); err != nil {
			return 0, fmt.Errorf("publishing new archive without replacement: %w", err)
		}
	case "report pack":
		err = json.NewEncoder(t.out).Encode(struct {
			ID      string `json:"id"`
			Archive string `json:"archive"`
		}{t.expected, t.dest})
	case "resolve destination checkout":
		t.dir, err = threadCWD(t.checkout)
	case "open approved archive":
		t.file, err = threadFile(t.archive)
	case "archive size":
		st, err := t.file.Stat()
		if err != nil {
			return 0, err
		}
		t.tar = tar.NewReader(t.file)
		return uint64(st.Size()) + 1, nil
	case "next member":
		t.member, err = t.tar.Next()
		if err == io.EOF {
			return 10, nil
		}
		if err != nil {
			return 0, err
		}
		return uint64(nativethread.Member(t.member, arg&1 != 0, arg&2 != 0)) + 1, nil
	case "manifest identity":
		data, err := io.ReadAll(t.tar) // bounded by Vive before this effect
		if err != nil {
			return 0, err
		}
		var m threadFields
		if err := json.Unmarshal(data, &m); err != nil {
			return 0, err
		}
		var version int
		if json.Unmarshal(m["version"], &version) != nil || !nativethread.ManifestID(version, t.expected, m.text("id")) {
			return 2, nil
		}
	case "begin journal":
		if t.reader == nil {
			t.reader = bufio.NewReaderSize(t.tar, 2*bufio.MaxScanTokenSize)
		} else {
			t.reader.Reset(t.tar)
		}
	case "packed header":
		// Keep the prefetched bytes for the reference scanner, including any
		// message bytes in the window after the first two header lines.
		prefix, err := t.reader.Peek(t.reader.Size())
		if err != nil && err != io.EOF {
			return 0, err
		}
		packed, err := decodeThreadHeader(bytes.NewReader(prefix), t.member.Name)
		if err != nil {
			return 0, err
		}
		if !nativethread.PackedID(t.expected, packed.ID) {
			return 2, nil
		}
		if arg != 0 && nativethread.SessionResult(false, t.expected, packed.ID, t.journal.CWD, t.journal.CWD, packed.CWD) != nativethread.SameID {
			return 3, nil
		}
	case "inventory blob":
		err = t.inventory.Packed(t.member.Name[len("blobs/"):])
	case "scan references":
		err = threadBlobRefs(t.reader, &t.inventory)
	case "finish inventory":
		t.missing, err = t.inventory.Missing()
		if len(t.missing) != 0 {
			fmt.Fprintf(os.Stderr, "warning: archive lacks %d referenced image blob(s); those attachments may be missing after import\n", len(t.missing))
		}
	case "rewind approved inode":
		_, err = t.file.Seek(0, io.SeekStart)
	case "omp unpack fd":
		cmd := exec.Command(t.omp, "session", "unpack", "/proc/self/fd/3", "--cwd", t.dir)
		cmd.ExtraFiles = []*os.File{t.file}
		cmd.Stderr, cmd.Stdout = os.Stderr, &t.nativePath
		if err := cmd.Run(); err != nil {
			return 0, fmt.Errorf("OMP unpack: %w", err)
		}
	case "landed header":
		path := nativethread.ResultPath(t.nativePath.buf.Bytes())
		if path == "" {
			return 0, errors.New("OMP unpack did not return one absolute journal path; no binding changed")
		}
		t.journal, err = readThreadHeader(path)
	case "landed identity":
		return uint64(nativethread.SessionResult(true, t.expected, t.journal.ID, t.dir, t.dir, t.journal.CWD)) + 1, nil
	case "report import":
		mode := "same-id"
		if arg == nativethread.Fork {
			mode = "fork"
			fmt.Fprintf(os.Stderr, "warning: unpack produced independent fork %s, not the original conversation %s; no binding changed\n", t.journal.ID, t.expected)
		}
		err = json.NewEncoder(t.out).Encode(struct {
			threadInfo
			SourceID string   `json:"source_id"`
			Identity string   `json:"identity"`
			Missing  []string `json:"missing_archive_blobs"`
		}{t.journal, t.expected, mode, t.missing})
	default:
		return 0, fmt.Errorf("unknown native transfer effect %q", op)
	}
	return 1, err
}

// The native scanner owns the restart offset. Keep a partial reference in
// the reader's existing buffer; never allocate a journal-sized byte slice.
func threadBlobRefs(r *bufio.Reader, inventory *nativethread.Inventory) error {
	for {
		window, err := r.Peek(r.Size())
		n, scanErr := inventory.Scan(window)
		if scanErr != nil {
			return scanErr
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return errors.New("OMP blob scan window too small")
		}
		r.Discard(n)
	}
}

// Linux accepts at most PATH_MAX-1 pathname bytes plus the optional LF. Do
// not buffer an unbounded diagnostic stream as if it were a selected path.
type journalOutput struct{ buf bytes.Buffer }

func (w *journalOutput) Write(p []byte) (int, error) {
	if len(p) > syscall.PathMax-w.buf.Len() {
		return 0, errors.New("OMP unpack returned an oversized path")
	}
	return w.buf.Write(p)
}
