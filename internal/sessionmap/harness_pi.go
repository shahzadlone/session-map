package sessionmap

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shahzadlone/session-map/internal/nativepiharness"
	"github.com/shahzadlone/session-map/internal/nativethread"
)

type piAdapter struct{ store }

const (
	piHeaderLimit = 64 << 10
	piRecordLimit = 64 << 20
	piFileLimit   = 1 << 30
)

func piUUID(id string) bool { return nativethread.PackedID(id, id) }

func piTimestamp(row threadFields) bool {
	_, err := time.Parse(time.RFC3339Nano, row.text("timestamp"))
	return err == nil
}

func piJournalPath(path string) (string, error) {
	if !nativepiharness.Journal(filepath.Base(path)) {
		return "", errors.New("expected an exact Pi .jsonl file path, not an ID or prefix")
	}
	return piExplicitPath(path)
}

func piExplicitPath(path string) (string, error) {
	_, leaf := filepath.Split(path)
	if leaf == "" || leaf == "." || !utf8.ValidString(path) {
		return "", errors.New("expected an explicit file path")
	}
	for component := range strings.SplitSeq(path, "/") {
		if component == ".." {
			return "", errors.New("parent traversal in Pi file path")
		}
	}
	return filepath.Abs(path)
}

// Pi writes one session header first. Do not scan ahead for one, take a
// body-supplied cwd, or ask Pi to initialize an empty/missing file.
func piHeader(r *bufio.Reader, path string) (threadInfo, int, error) {
	line, err := r.ReadSlice('\n')
	if err != nil && err != io.EOF {
		return threadInfo{}, 0, fmt.Errorf("reading Pi header: %w", err)
	}
	var row threadFields
	if !utf8.Valid(line) || json.Unmarshal(line, &row) != nil {
		return threadInfo{}, 0, errors.New("missing or malformed Pi session header")
	}
	version := 1 // Pi treats absent version as v1.
	if raw, ok := row["version"]; ok {
		version = 0
		if err := json.Unmarshal(raw, &version); err != nil {
			return threadInfo{}, 0, errors.New("invalid Pi session version")
		}
	}
	info := threadInfo{ID: row.text("id"), CWD: row.text("cwd"), Path: path}
	if !nativepiharness.Header(version, piUUID(info.ID), piTimestamp(row), row.text("type"), info.CWD) || strings.IndexByte(info.CWD, 0) >= 0 {
		return threadInfo{}, 0, errors.New("expected a Pi v1–3 session header with UUID, timestamp and absolute cwd")
	}
	return info, version, nil
}

// Parse JSONL records without interpreting embedded data, running extensions,
// following references, or losing bytes to JSON reserialization. Reject broken
// ancestry (including cycles); Pi navigates that tree on resume.
func piEntries(r io.Reader, version int) error {
	s := bufio.NewScanner(r)
	s.Buffer(nil, piRecordLimit)
	ids := make(map[string]struct{})
	for n := 2; s.Scan(); n++ {
		line := bytes.Trim(s.Bytes(), " \t\r")
		if len(line) == 0 {
			continue
		}
		var row threadFields
		bad := func() error { return fmt.Errorf("malformed or unsupported Pi session entry on line %d", n) }
		if !utf8.Valid(line) || json.Unmarshal(line, &row) != nil {
			return bad()
		}
		kind, id := row.text("type"), row.text("id")
		_, duplicate := ids[id]
		parentOK := bytes.Equal(row["parentId"], []byte("null"))
		if !parentOK {
			_, parentOK = ids[row.text("parentId")]
		}
		roleOK := false
		if kind == "message" {
			var msg threadFields
			roleOK = json.Unmarshal(row["message"], &msg) == nil && msg.text("role") != ""
		}
		if !nativepiharness.Entry(version, id != "" && !duplicate, parentOK, piTimestamp(row), roleOK, kind) {
			return bad()
		}
		if version >= 2 {
			ids[id] = struct{}{}
		}
	}
	return s.Err()
}

func (piAdapter) inspect(path string) (threadInfo, error) {
	abs, err := piJournalPath(path)
	if err != nil {
		return threadInfo{}, err
	}
	f, err := openJournalFile(abs)
	if err != nil {
		return threadInfo{}, err
	}
	defer f.Close()
	info, _, err := piHeader(bufio.NewReaderSize(f, piHeaderLimit), abs)
	return info, err
}

func (piAdapter) launch(exe, cwd, path, id string) ([]string, error) {
	argv := []string{exe, "--session", path}
	if !nativepiharness.Approval(true, "pi", path, argv) {
		return nil, errors.New("invalid exact Pi executable or journal path")
	}
	abs, err := piJournalPath(path)
	if err != nil {
		return nil, err
	}
	if abs != path {
		return nil, errors.New("Pi journal path must be canonical")
	}
	dir, err := threadCWD(cwd)
	if err != nil {
		return nil, err
	}
	if dir != cwd {
		return nil, errors.New("approved Pi working directory is no longer canonical")
	}
	f, err := openJournalFile(abs)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if err := piSnapshot(f, nil, threadInfo{ID: id, CWD: dir, Path: abs}); err != nil {
		return nil, err
	}
	return argv, nil
}

func (a piAdapter) verify(b binding) error {
	if b.ThreadID != "" || !nativepiharness.Approval(b.local(), b.Harness, b.Journal, b.Argv) {
		return errors.New("invalid exact Pi launch approval")
	}
	_, err := a.launch(b.Argv[0], b.Dir, b.Journal, b.HarnessID)
	return err
}
