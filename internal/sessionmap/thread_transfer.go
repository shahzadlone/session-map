package sessionmap

import (
	"archive/tar"
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
)

// Transfers are short-lived lock owners. Unlike a launch, never pass their
// lease on to the native CLI or processes it might leave running.
func (s store) transferLease(id string) (*os.File, error) {
	f, err := s.threadLease(id)
	if err == nil {
		syscall.CloseOnExec(int(f.Fd()))
	}
	return f, err
}

func (s store) packThread(path, dest string, out io.Writer) error {
	h, err := readThreadHeader(path)
	if err != nil {
		return err
	}
	lease, err := s.transferLease(h.ID)
	if err != nil {
		return err
	}
	defer lease.Close()
	p, err := threadOMP()
	if err != nil {
		return err
	}
	abs, err := filepath.Abs(dest)
	if err != nil {
		return err
	}
	if _, err = os.Lstat(abs); err == nil {
		return fmt.Errorf("archive already exists: %q", abs)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// OMP's native pack replaces its output. Stage privately and publish by
	// no-replace hard link on the same filesystem, even if two packs race.
	dir, err := os.MkdirTemp(filepath.Dir(abs), ".thread-pack-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	staged := filepath.Join(dir, "session.tar")
	cmd := exec.Command(p, "session", "pack", h.Path, staged)
	cmd.Stderr = os.Stderr // OMP warns here about referenced blobs it could not pack.
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("OMP pack: %w", err)
	}
	if err := os.Chmod(staged, 0600); err != nil {
		return err
	}
	if err := os.Link(staged, abs); err != nil {
		return fmt.Errorf("publishing new archive without replacement: %w", err)
	}
	return json.NewEncoder(out).Encode(struct {
		ID      string `json:"id"`
		Archive string `json:"archive"`
	}{h.ID, abs})
}

// Native unpack validates blob checksums, but (unlike pack) does not warn
// about references omitted from an incomplete archive. Check membership in
// the transfer, not whether this host happens to have that blob cached.
func inspectThreadPack(f *os.File, expected string) ([]string, error) {
	const maxArchive = 2 << 30 // native OMP's in-memory archive limit
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.Size() > maxArchive {
		return nil, errors.New("OMP archive exceeds 2 GiB")
	}
	have := map[string]bool{}
	refs := map[string]bool{}
	manifest := false
	tr := tar.NewReader(f)
	buf := bufio.NewReaderSize(nil, 32*1024)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		// Only canonical regular members/directories: an alternate spelling or
		// link must never make the native reader select a different manifest.
		name := h.Name
		if h.Typeflag == tar.TypeDir {
			name = strings.TrimSuffix(name, "/")
		} else if h.Typeflag != tar.TypeReg {
			return nil, errors.New("unexpected non-regular OMP pack member")
		}
		if name == "." || !fs.ValidPath(name) || strings.ContainsRune(name, '\\') {
			return nil, errors.New("invalid OMP pack member name")
		}
		switch {
		case h.Name == "manifest.json":
			var m threadFields
			if manifest || h.Size > 64*1024 {
				return nil, errors.New("ambiguous or oversized OMP manifest")
			}
			if err := json.NewDecoder(tr).Decode(&m); err != nil {
				return nil, err
			}
			var version int
			if json.Unmarshal(m["version"], &version) != nil || version != 1 || m.text("id") != expected {
				return nil, errors.New("OMP manifest does not match the approved UUID and archive version; nothing imported")
			}
			manifest = true
		case h.Typeflag == tar.TypeReg && strings.HasPrefix(h.Name, "blobs/"):
			hash := strings.TrimPrefix(h.Name, "blobs/")
			if digestPattern.MatchString(hash) {
				have[hash] = true
			}
		case h.Name == "session.jsonl" || (strings.HasPrefix(h.Name, "artifacts/") && strings.HasSuffix(h.Name, ".jsonl")):
			buf.Reset(tr)
			if err := threadBlobRefs(buf, refs); err != nil {
				return nil, err
			}
		}
	}
	if !manifest {
		return nil, errors.New("missing OMP pack manifest; nothing imported")
	}
	missing := []string{}
	for hash := range refs {
		if !have[hash] {
			missing = append(missing, hash)
		}
	}
	sort.Strings(missing)
	return missing, nil
}

// Scan without materializing transcripts or assuming that a single JSONL
// message fits in RAM. Peek handles a reference spanning a buffer boundary.
func threadBlobRefs(r *bufio.Reader, refs map[string]bool) error {
	const prefix = "lob:sha256:" // ReadSlice consumes the first 'b'.
	for {
		_, err := r.ReadSlice('b')
		switch err {
		case io.EOF:
			return nil
		case bufio.ErrBufferFull:
			continue
		case nil:
		default:
			return err
		}
		p, _ := r.Peek(len(prefix) + 64)
		if len(p) == len(prefix)+64 && bytes.HasPrefix(p, []byte(prefix)) && digestPattern.Match(p[len(prefix):]) {
			refs[string(p[len(prefix):])] = true
			r.Discard(len(p))
		}
	}
}

func (s store) unpackThread(expected, archive, cwd string, out io.Writer) error {
	lease, err := s.transferLease(expected)
	if err != nil {
		return err
	}
	defer lease.Close()
	dir, err := threadCWD(cwd)
	if err != nil {
		return err
	}
	f, err := threadFile(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	missing, err := inspectThreadPack(f, expected)
	if err != nil {
		return err
	}
	if len(missing) != 0 {
		fmt.Fprintf(os.Stderr, "warning: archive lacks %d referenced image blob(s); those attachments may be missing after import\n", len(missing))
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	p, err := threadOMP()
	if err != nil {
		return err
	}
	// Import the approved inode, not a fresh lookup of the archive pathname.
	cmd := exec.Command(p, "session", "unpack", "/proc/self/fd/3", "--cwd", dir)
	cmd.ExtraFiles = []*os.File{f}
	cmd.Stderr = os.Stderr // keep native replaced/forked notes and diagnostics
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("OMP unpack: %w", err)
	}
	// The native CLI contract is one path, not shell text. Do not select it,
	// authorize a host command, or use untrusted content as a working dir.
	path := strings.TrimSuffix(stdout.String(), "\n")
	if !filepath.IsAbs(path) || strings.ContainsAny(path, "\r\n") {
		return errors.New("OMP unpack did not return one absolute journal path; no binding changed")
	}
	h, err := readThreadHeader(path)
	if err != nil {
		return err
	}
	if h.CWD != dir {
		return errors.New("unpacked OMP header cwd does not match selected destination; no binding changed")
	}
	mode := "same-id"
	if h.ID != expected {
		mode = "fork"
		fmt.Fprintf(os.Stderr, "warning: unpack produced independent fork %s, not the original conversation %s; no binding changed\n", h.ID, expected)
	}
	return json.NewEncoder(out).Encode(struct {
		threadInfo
		SourceID string   `json:"source_id"`
		Identity string   `json:"identity"`
		Missing  []string `json:"missing_archive_blobs"`
	}{h, expected, mode, missing})
}
