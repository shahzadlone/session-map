package sessionmap

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The same process tests cover both the go install entry and the shipped
// native executable. Keep the recorder and its fake runtime in TestMain.
func cliExecutable(t *testing.T) string {
	t.Helper()
	if native := os.Getenv("SESSION_MAP_TEST_BINARY"); native != "" {
		return native
	}
	name, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return name
}

func TestEntryArgv(t *testing.T) {
	exe, home := cliExecutable(t), t.TempDir()
	run := func(withHome bool, args ...string) (string, error) {
		cmd := exec.Command(exe, args...)
		cmd.Dir = home
		cmd.Env = []string{"SESSION_MAP_PANE_TEST=run", "PATH=/no-programs"}
		if withHome {
			cmd.Env = append(cmd.Env, "HOME="+home)
		}
		b, err := cmd.CombinedOutput()
		return string(b), err
	}
	// Help and flag diagnostics precede even the default-location lookup.
	for _, a := range [][]string{{"help"}, {"-h"}, {"-help"}, {"--help"}, {"-h=false"}, {"--help", "list"},
		{"--map", "a", "help"}, {"--", "help"}, {"--", "--help"}} {
		if got, err := run(false, a...); err != nil || got != usage+"\n" {
			t.Errorf("%q: output %q, error %v", a, got, err)
		}
	}
	for _, tc := range []struct {
		a    []string
		want string
	}{
		{[]string{"--map"}, "flag needs an argument: -map"},
		{[]string{"---map"}, "bad flag syntax: ---map"},
		{[]string{"--maps=x"}, "flag provided but not defined: -maps"},
	} {
		got, err := run(false, tc.a...)
		if err == nil || strings.TrimPrefix(got, "session-map: ") != tc.want+"\n" {
			t.Errorf("%q: output %q, error %v", tc.a, got, err)
		}
	}
	for _, a := range [][]string{{"--", "-h"}, {"--", "--map=value"}, {"help", "--map=x"}, {"--", "--help", "x"}, {""}} {
		if got, err := run(true, a...); err == nil || !strings.Contains(got, "unknown command") {
			t.Errorf("%q: output %q, error %v", a, got, err)
		}
	}
	if got, err := run(true, "list", "-map", "not-global"); err == nil || !strings.Contains(got, "invalid arguments for list") {
		t.Errorf("flags following the verb: output %q, error %v", got, err)
	}
	// The last map binding wins, including unusual literal bytes and values
	// resembling options. Verify actual placement, not just a parser trace.
	for _, path := range []string{"--help", "--", " \t~/a==* $PWD\n"} {
		if got, err := run(true, "--map=unused", "-map", path, "init"); err != nil {
			t.Fatalf("create %q: %s (%v)", path, got, err)
		}
		if _, err := os.Stat(filepath.Join(home, path)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "unused")); !os.IsNotExist(err) {
		t.Fatal("an overridden map path was used", err)
	}
}
