package sessionmap

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/shahzadlone/session-map/internal/nativeclaude"
)

const claudeTransferUsage = `session-map harness claude pack JOURNAL NEW.claude-pack
session-map harness claude unpack BUNDLE.claude-pack UUID ORIGINAL_CWD NEW_PROJECT_TRANSCRIPT.jsonl`

type claudeOutput struct {
	f *os.File
	remaining int64
	line int
}

func (w *claudeOutput) Write(p []byte) (int, error) {
	if int64(len(p)) > w.remaining || len(p) >= w.line { return 0, errors.New("projected Claude conversation exceeds transfer limit") }
	n, err := w.f.Write(p)
	w.remaining -= int64(n)
	return n, err
}

func (a claudeAdapter) transfer(args []string, out io.Writer) error {
	var journal, bundle, id, checkout string
	mode := nativeclaude.Request(args)
	switch mode {
	case nativeclaude.Pack:
		journal, bundle = args[1], args[2]
		id = claudeIdentity(journal)
	case nativeclaude.Unpack:
		bundle, id, journal = args[1], args[2], args[4]
		var err error
		checkout, err = threadCWD(args[3])
		if err != nil { return err }
	default:
		return errors.New(claudeTransferUsage)
	}
	journal, err := claudePath(journal)
	if err != nil { return err }
	if err := claudeLocation(journal); err != nil { return err }
	if !nativeclaude.Filename(filepath.Base(journal), id) { return errors.New("expected the exact lowercase UUID.jsonl filename") }
	bundle, err = claudePath(bundle)
	if err != nil { return err }
	if filepath.Ext(bundle) != ".claude-pack" { return errors.New("expected a .claude-pack conversation bundle") }
	lease, err := a.harnessLease("claude", id)
	if err != nil { return err }
	defer lease.Close()
	source, dest := journal, bundle
	if mode == nativeclaude.Unpack {
		source, dest = bundle, journal
		// Never reattach unrelated or orphaned native subagent/tool sidecars.
		_, err := os.Lstat(strings.TrimSuffix(journal, ".jsonl"))
		if !errors.Is(err, os.ErrNotExist) {
			if err != nil { return err }; return errors.New("destination already has Claude session sidecars; refusing merge")
		}
	}
	f, err := openJournalFile(source)
	if err != nil { return err }
	defer f.Close()
	var digest [sha256.Size]byte
	if mode == nativeclaude.Unpack {
		prefix := make([]byte,len(nativeclaude.Prefix))
		if _, err := io.ReadFull(f, prefix); err != nil || string(prefix) != nativeclaude.Prefix { return errors.New("not a version 1 Claude conversation bundle") }
		if _, err := io.ReadFull(f, digest[:]); err != nil { return errors.New("truncated Claude conversation bundle") }
	}
	var info threadInfo
	err = publishJournal(dest, func(stage *os.File) error {
		maxSize, maxLine, _ := nativeclaude.Limits()
		w := claudeOutput{f:stage, remaining:maxSize, line:maxLine}
		hash := sha256.New()
		var rawDigest io.Writer = hash
		var writer io.Writer = &w
		if mode == nativeclaude.Pack {
			if _, err := io.WriteString(stage, nativeclaude.Prefix); err != nil { return err }
			if _, err := stage.Seek(sha256.Size,io.SeekCurrent); err != nil { return err }
			rawDigest = nil
			writer = io.MultiWriter(writer, hash)
		}
		var err error
		info, err = claudeScan(f, journal, id, writer, rawDigest)
		if err != nil { return err }
		if mode == nativeclaude.Pack {
			_, err = stage.WriteAt(hash.Sum(digest[:0]), int64(len(nativeclaude.Prefix)))
			return err
		}
		if !nativeclaude.ImportOK(digest[:], hash.Sum(nil), checkout, info.CWD) { return errors.New("Claude conversation bundle digest or original checkout mismatch") }
		return nil
	})
	if err != nil { return fmt.Errorf("Claude conversation transfer: %w", err) }
	return json.NewEncoder(out).Encode(struct {
		ID string `json:"id"`
		CWD string `json:"cwd"`
		Output string `json:"output"`
	}{info.ID, info.CWD, dest})
}
