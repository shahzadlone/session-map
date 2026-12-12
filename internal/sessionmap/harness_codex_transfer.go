package sessionmap

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/shahzadlone/session-map/internal/nativecodex"
)

var codexMagic = nativecodex.Prefix

const codexTransferUsage = "harness codex pack ROLLOUT.jsonl NEW.codex-pack | harness codex unpack UUID ARCHIVE.codex-pack ORIGINAL_CWD NEW_ROLLOUT.jsonl"

// Copy exactly the bytes being checked. Never follow paths inside messages,
// extract neighboring files, start Codex, or install project configuration.
func codexCopy(src, dst *os.File, expect threadInfo) ([32]byte, error) {
	var digest [sha256.Size]byte
	pos, err := src.Seek(0, io.SeekCurrent)
	if err != nil {
		return digest, err
	}
	before, err := src.Stat()
	if err != nil {
		return digest, err
	}
	size := before.Size() - pos
	if size <= 0 || size > codexFileLimit {
		return digest, errors.New("Codex journal must be nonempty and at most 1 GiB")
	}
	var last [1]byte
	if _, err := src.ReadAt(last[:], before.Size()-1); err != nil || last[0] != '\n' {
		return digest, errors.New("Codex rollout must end with a complete newline-terminated record")
	}
	r := &io.LimitedReader{R: src, N: size + 1}
	var reader io.Reader = r
	var h hash.Hash
	if dst != nil {
		h = sha256.New()
		io.WriteString(h, filepath.Base(expect.Path))
		reader = io.TeeReader(r, io.MultiWriter(dst, h))
	}
	scan := codexScanner(reader)
	if !scan.Scan() {
		if err := scan.Err(); err != nil {
			return digest, err
		}
		return digest, errors.New("missing Codex journal header")
	}
	info, paged, err := codexHeader(scan.Bytes(), expect.Path)
	if err != nil {
		return digest, err
	}
	if info.ID != expect.ID || info.CWD != expect.CWD {
		return digest, errors.New("Codex journal does not match the explicit UUID and checkout")
	}
	conversation := false
	for ordinal := uint64(1); scan.Scan(); ordinal++ {
		row, err := codexFields(scan.Bytes())
		if err != nil {
			return digest, fmt.Errorf("invalid Codex record %d: %w", ordinal, err)
		}
		kind := row.text("type")
		payload := row["payload"]
		_, timestampErr := time.Parse(time.RFC3339Nano, row.text("timestamp"))
		if !nativecodex.Row(kind) || timestampErr != nil || len(payload) == 0 || payload[0] != '{' {
			return digest, fmt.Errorf("unsupported or incomplete Codex record %d", ordinal)
		}
		if paged && string(row["ordinal"]) != strconv.FormatUint(ordinal, 10) {
			return digest, errors.New("missing or out-of-sequence paginated Codex record")
		}
		if !conversation && (kind == "response_item" || kind == "event_msg") {
			var p threadFields
			if err := json.Unmarshal(payload, &p); err != nil {
				return digest, err
			}
			subtype := p.text("type")
			var item threadFields
			canonical := false
			if paged && subtype == "item_completed" && kind == "event_msg" {
				item, err = codexFields(p["item"])
				if err != nil {
					return digest, err
				}
				content := item["content"]
				canonical = p.text("thread_id") == expect.ID && p.text("turn_id") != "" && item.text("id") != "" && len(content) > 2 && content[0] == '['
			}
			conversation = nativecodex.Message(paged, canonical, kind, subtype, p.text("role"), item.text("type"))
		}
	}
	if err := scan.Err(); err != nil {
		return digest, err
	}
	if !conversation {
		return digest, errors.New("Codex rollout contains no native transcript message (paginated threads require a completed message item, not a preview)")
	}
	after, err := src.Stat()
	if err != nil {
		return digest, err
	}
	if r.N != 1 || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		return digest, errors.New("Codex journal changed during transfer; stop its writer before packing")
	}
	if h != nil {
		h.Sum(digest[:0])
	}
	return digest, nil
}

func (a codexAdapter) transfer(args []string, out io.Writer) error {
	mode := nativecodex.Request(args)
	if mode == 0 {
		return errors.New(codexTransferUsage)
	}
	var info threadInfo
	var bundle, source, dest string
	var err error
	if mode == 1 {
		info, err = a.inspect(args[1])
		if err != nil {
			return err
		}
		bundle, err = codexPath(args[2])
		source, dest = info.Path, bundle
	} else {
		info.ID = args[1]
		info.CWD, err = threadCWD(args[3])
		if err != nil {
			return err
		}
		info.Path, err = codexPath(args[4])
		if err != nil {
			return err
		}
		if !codexName(info.Path, info.ID) {
			return errors.New("import requires the exact rollout basename for the selected UUID")
		}
		bundle, err = codexPath(args[2])
		source, dest = bundle, info.Path
	}
	if err != nil {
		return err
	}
	lease, err := a.harnessLease("codex", info.ID)
	if err != nil {
		return err
	}
	defer lease.Close()
	f, err := openJournalFile(source)
	if err != nil {
		return err
	}
	defer f.Close()
	var expected [sha256.Size]byte
	name := filepath.Base(info.Path)
	if mode == 2 {
		home, err := codexHome()
		if err != nil {
			return err
		}
		if !codexActive(home, dest) {
			return errors.New("unpack requires an explicit new destination under CODEX_HOME/sessions")
		}
		count, _, err := codexCandidates(home, info.ID, dest)
		if err != nil {
			return err
		}
		if count != 0 {
			return errors.New("a Codex rollout of this UUID already exists; refusing merge")
		}
		reg, err := codexRegistryHome(home)
		if err != nil {
			return err
		}
		index, err := codexIndex(reg, info)
		if err != nil {
			return err
		}
		if index == 0 {
			id := sqlCodexText(info.ID)
			query := "SELECT 2 WHERE EXISTS(SELECT 1 FROM thread_history_projection_state WHERE thread_id=" + id + ") OR EXISTS(SELECT 1 FROM thread_items WHERE thread_id=" + id + ") OR EXISTS(SELECT 1 FROM thread_turns WHERE thread_id=" + id + ");"
			index, err = codexDecision(filepath.Join(reg, "thread_history_1.sqlite"), query)
			if err != nil {
				return err
			}
		}
		if !nativecodex.Importable(codexActive(home, dest), count, index) {
			return errors.New("a Codex registry record of this UUID already exists; use a fresh destination profile")
		}
		head := make([]byte, len(codexMagic)+len(name)+1)
		if _, err := io.ReadFull(f, head[:]); err != nil || string(head[:]) != codexMagic+name+"\n" {
			return errors.New("expected a v1 Codex conversation bundle with the original rollout filename")
		}
		if _, err := io.ReadFull(f, expected[:]); err != nil {
			return err
		}
	}
	err = publishJournal(dest, func(stage *os.File) error {
		if mode == 1 {
			if _, err := io.WriteString(stage, codexMagic+name+"\n"); err != nil {
				return err
			}
			if _, err := stage.Write(expected[:]); err != nil {
				return err
			}
		}
		digest, err := codexCopy(f, stage, info)
		if err != nil {
			return err
		}
		if mode == 2 {
			if !bytes.Equal(expected[:], digest[:]) {
				return errors.New("Codex bundle digest mismatch")
			}
			return nil
		}
		_, err = stage.WriteAt(digest[:], int64(len(codexMagic)+len(name)+1))
		return err
	})
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(struct {
		ID     string `json:"id"`
		CWD    string `json:"cwd"`
		Output string `json:"output"`
	}{info.ID, info.CWD, dest})
}
