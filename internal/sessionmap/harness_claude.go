package sessionmap

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shahzadlone/session-map/internal/nativeclaude"
)

type claudeAdapter struct{ store }

// --resume takes a transcript PATH. Restrict it to the active storage root,
// not just any copy of the UUID: later writes and sidecars belong to a project.
func claudeProjects() (string, error) {
	if os.Getenv("CLAUDE_CODE_PROJECT_DIR_NAME") != "" {
		return "", errors.New("Claude custom project directory names are unsupported")
	}
	root := os.Getenv("CLAUDE_CONFIG_DIR")
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil { return "", err }
		root = filepath.Join(home, ".claude")
	}
	if !filepath.IsAbs(root) || filepath.Clean(root) != root { return "", errors.New("Claude config directory must be an absolute canonical path") }
	return filepath.Join(root, "projects"), nil
}

func claudePath(path string) (string, error) {
	if path == "" || strings.Contains("/"+path+"/", "/../") { return "", errors.New("expected an explicit path without traversal") }
	return filepath.Abs(path)
}

func claudeLocation(path string) error {
	projects, err := claudeProjects()
	if err != nil { return err }
	if filepath.Dir(filepath.Dir(path)) != projects { return errors.New("expected an exact main transcript in the active Claude projects directory") }
	return nil
}

func claudeIdentity(path string) string { return strings.TrimSuffix(filepath.Base(path), ".jsonl") }

// Reject duplicate keys in authority-bearing objects. Do not let a human
// reviewing one cwd/UUID see a different field from the native JSON reader.
func claudeObject(raw []byte) (threadFields, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	tok, err := d.Token()
	if err != nil || tok != json.Delim('{') { return nil, errors.New("expected a Claude JSON object") }
	fields := make(threadFields)
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok { return nil, errors.New("invalid Claude JSON key") }
		if _, dup := fields[name]; dup { return nil, errors.New("duplicate Claude JSON key") }
		var value json.RawMessage
		if err := d.Decode(&value); err != nil { return nil, err }
		fields[name] = value
	}
	if _, err := d.Token(); err != nil { return nil, err }
	if _, err := d.Token(); err != io.EOF { return nil, errors.New("trailing Claude JSON") }
	return fields,nil
}

func (claudeAdapter) inspect(path string) (threadInfo, error) {
	abs, err := claudePath(path)
	if err != nil { return threadInfo{}, err }
	if err := claudeLocation(abs); err != nil { return threadInfo{}, err }
	f, err := openJournalFile(abs)
	if err != nil { return threadInfo{}, err }
	defer f.Close()
	return claudeScan(f, abs, claudeIdentity(abs), nil, nil)
}

func (claudeAdapter) launch(exe, cwd, path, id string) ([]string, error) {
	argv := []string{exe, "--permission-mode", "default", "--resume", path}
	if !nativeclaude.Layout(cwd, filepath.Base(filepath.Dir(path)), filepath.Base(path), id) || !nativeclaude.Authorization(true, "claude", "", path, id, id, cwd, cwd, cwd, argv) { return nil, errors.New("invalid exact Claude launch") }
	return argv, nil
}

func (a claudeAdapter) verify(b binding) error {
	info, err := a.inspect(b.Journal)
	if err != nil { return err }
	dir, err := threadCWD(b.Dir)
	if err != nil { return err }
	if info.Path != b.Journal || !nativeclaude.Authorization(b.local(), b.Harness, b.ThreadID, b.Journal, b.HarnessID, info.ID, b.Dir, dir, info.CWD, b.Argv) { return errors.New("Claude authorization no longer selects this exact transcript and checkout") }
	return nil
}

// Scan a single opened inode. Never follow paths in messages. Native policy
// decides which recognized rows belong in the conversation projection; a new
// chain-bearing format must not silently flatten into a partial conversation.
func claudeScan(f *os.File, journalPath, id string, dest, rawDigest io.Writer) (threadInfo, error) {
	var info threadInfo
	maxSize, maxLine, maxRows := nativeclaude.Limits()
	st, err := f.Stat()
	if err != nil { return info, err }
	start, err := f.Seek(0, io.SeekCurrent)
	if err != nil { return info, err }
	size := st.Size()-start
	if size <= 0 || size > maxSize { return info, errors.New("invalid Claude transcript size") }
	input := &io.LimitedReader{R:f, N:size+1}
	var reader io.Reader = input
	if rawDigest != nil { reader = io.TeeReader(reader, rawDigest) }
	scan := bufio.NewScanner(reader)
	scan.Buffer(make([]byte, 32<<10), maxLine)
	var enc *json.Encoder
	if dest != nil { enc = json.NewEncoder(dest); enc.SetEscapeHTML(false) }
	seen := make(map[string]struct{})
	var cwd string
	messages := 0
	for i := 1; scan.Scan(); i++ {
		if i > maxRows { return info, errors.New("Claude transcript exceeds record limit") }
		if !utf8.Valid(scan.Bytes()) { return info, fmt.Errorf("invalid UTF-8 in Claude record %d", i) }
		row, err := claudeObject(scan.Bytes())
		if err != nil { return info, fmt.Errorf("Claude record %d: %w", i, err) }
		kind, rid, rcwd, mid := row.text("type"), row.text("sessionId"), row.text("cwd"), row.text("uuid")
		if (row["sessionId"] != nil && rid == "") || (row["cwd"] != nil && rcwd == "") { return info, fmt.Errorf("invalid Claude identity field at record %d", i) }
		var msg threadFields
		if kind == "user" || kind == "assistant" {
			msg, err = claudeObject(row["message"])
			if err != nil { return info, fmt.Errorf("Claude message %d: %w", i, err) }
		}
		_, parentSeen := seen[row.text("parentUuid")]
		parentOK := parentSeen || (len(seen) == 0 && bytes.Equal(row["parentUuid"], []byte("null")))
		action := nativeclaude.Record(kind, rid, rcwd, id, cwd, mid, msg.text("role"), row.text("version"), bytes.Equal(row["isSidechain"], []byte("false")), parentOK)
		if action == nativeclaude.Unsupported { return info, fmt.Errorf("unsupported Claude format, chain, or project identity at record %d", i) }
		if cwd == "" { cwd = rcwd }
		if action == nativeclaude.Metadata { continue }
		if _, dup := seen[mid]; dup { return info, fmt.Errorf("duplicate Claude message UUID at record %d", i) }
		seen[mid] = struct{}{}
		if action == nativeclaude.Chained {
			if enc != nil { return info, fmt.Errorf("record %d contains native non-message chain state; refusing partial conversation transfer", i) }
			continue
		}
		content := msg["content"]
		if len(content) == 0 || (content[0] != '[' && content[0] != '"') { return info, fmt.Errorf("invalid Claude message content at record %d", i) }
		if _, err := time.Parse(time.RFC3339Nano, row.text("timestamp")); err != nil { return info, fmt.Errorf("invalid Claude message timestamp at record %d", i) }
		messages++
		if enc != nil {
			for _, key := range [...]string{"isMeta", "isVisibleInTranscriptOnly", "isCompactSummary"} {
				if raw := row[key]; raw != nil && !bytes.Equal(raw, []byte("false")) { return info, fmt.Errorf("cannot safely flatten %s message at record %d", key, i) }
			}
			for k := range row { if !nativeclaude.Field(false, k) { delete(row, k) } }
			if err := claudeProjectMessage(kind, msg); err != nil { return info, fmt.Errorf("Claude message %d: %w", i, err) }
			if row["userType"] != nil && row.text("userType") != "external" { return info, fmt.Errorf("unsupported Claude user type at record %d", i) }
			row["message"], err = json.Marshal(msg)
			if err != nil { return info, err }
			if err := enc.Encode(row); err != nil { return info, err }
		}
	}
	if err := scan.Err(); err != nil { return info, fmt.Errorf("reading bounded Claude journal: %w", err) }
	if input.N != 1 { return info, errors.New("Claude transcript changed size while reading") }
	end, err := f.Stat()
	if err != nil { return info, err }
	if st.Size() != end.Size() || st.ModTime() != end.ModTime() { return info, errors.New("Claude journal changed while reading; stop the writer first") }
	if messages == 0 || filepath.Clean(cwd) != cwd || !nativeclaude.Layout(cwd, filepath.Base(filepath.Dir(journalPath)), filepath.Base(journalPath), id) { return info, errors.New("expected Claude conversation messages for this exact UUID and original encoded project directory") }
	return threadInfo{ID:id, CWD:cwd, Path:journalPath}, nil
}
