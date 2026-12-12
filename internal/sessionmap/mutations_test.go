package sessionmap

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnsafeFolderImportDoesNotPublishPrefix(t *testing.T) {
	s := sandbox(t)
	dir := t.TempDir()
	for _, name := range []string{"alpha", "zeta\nunsafe"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{dir}, {"--apply", dir}} {
		var out bytes.Buffer
		err := s.command("import-folders", args, &out)
		if err == nil || !strings.Contains(err.Error(), `unsafe folder name "zeta\nunsafe"`) || out.Len() != 0 {
			t.Fatalf("%v: err=%v output=%q", args, err, out.String())
		}
	}
	if tr, err := s.load(); err != nil || len(tr.Entries) != 0 {
		t.Fatalf("rejected import changed map: %+v, %v", tr, err)
	}
}

func TestMachineBindGrammarPreservesPriorApproval(t *testing.T) {
	s := sandbox(t)
	id := run(t, s, "add", "local", "example")
	dir := t.TempDir()
	// Valid as an executable inode, deliberately not a runnable program.
	program := filepath.Join(dir, "program")
	if err := os.WriteFile(program, nil, 0700); err != nil {
		t.Fatal(err)
	}
	run(t, s, "bind", id, dir, "--", program, "original")
	before := run(t, s, "bindings")
	for _, args := range [][]string{
		{id, dir, "---", program}, {id, dir, "--", "relative"}, {id, dir, "--"},
		{id, dir, "--", program, "\xff"},
	} {
		var out bytes.Buffer
		if err := s.command("bind", args, &out); err == nil {
			t.Fatalf("accepted %q", args)
		}
	}
	if got := run(t, s, "bindings"); got != before {
		t.Fatalf("rejected bind changed approval: %s", got)
	}
}
