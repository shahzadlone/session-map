package sessionmap

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFirstRunListDoesNotWrite(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "cfg"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	s, err := locations("")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	for _, tc := range []struct {
		args []string
		want string
	}{{nil, "session-map init"}, {[]string{"--json"}, "[]"}} {
		out.Reset()
		if err := s.dispatch("list", tc.args, &out, true); err != nil || !strings.Contains(out.String(), tc.want) {
			t.Fatalf("%v: %s / %v", tc.args, out.String(), err)
		}
	}
	if entries, err := os.ReadDir(home); err != nil || len(entries) != 0 {
		t.Fatal("first browse wrote to disk", entries, err)
	}
	if err := s.dispatch("list", nil, &out, false); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("missing explicit map accepted", err)
	}
	run(t, s, "init")
	if err := os.WriteFile(s.path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.dispatch("list", []string{"--json"}, &out, true); err == nil {
		t.Fatal("corrupt default map treated as empty")
	}
}

func TestFirstRunPicker(t *testing.T) {
	for _, step := range []string{"quit", "initialize", "race"} {
		t.Run(step, func(t *testing.T) {
			p := startPane(t, store{private: filepath.Join(t.TempDir(), "state", "session-map")}, "")
			p.until(t, "Welcome to Session Map")
			file := filepath.Join(p.cmd.Dir, ".config", "session-map", "map.json")
			switch step {
			case "quit":
				p.send(t, "\x1b[200~i\x1b[201~\rq")
				p.finish(t)
				if _, err := os.Lstat(file); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("passive browse created map", err)
				}
			case "initialize":
				p.send(t, "i")
				p.until(t, "session-map add group Work")
				p.send(t, "q")
				p.finish(t)
				s := store{path: file}
				tr, err := s.load()
				if err != nil || len(tr.Entries) != 0 {
					t.Fatal(tr, err)
				}
			case "race":
				if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte("external writer"), 0600); err != nil {
					t.Fatal(err)
				}
				p.send(t, "i")
				p.until(t, "already exists")
				p.send(t, "q")
				p.finish(t)
				data, err := os.ReadFile(file)
				if err != nil || string(data) != "external writer" {
					t.Fatal("overwrote competing file", err)
				}
			}
		})
	}
}
