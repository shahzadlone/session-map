package sessionmap

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Opt in with an absolute Pi 1.9.1 executable from the locked Bay npm install
// and node on PATH. No model prompts; network isolation is mandatory here.
func TestPiReleaseRoundTripRPC(t *testing.T) {
	exe := os.Getenv("SESSION_MAP_TEST_PI_1_9_1")
	if exe == "" {
		t.Skip("set SESSION_MAP_TEST_PI_1_9_1 to the disposable release executable")
	}
	if !filepath.IsAbs(exe) {
		t.Fatal("expected absolute test executable")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	unshare, err := exec.LookPath("unshare")
	if err != nil {
		t.Fatal(err)
	}
	a := piDataAdapter(t)
	home, cwd, bucket := t.TempDir(), t.TempDir(), t.TempDir()
	older, newer := filepath.Join(bucket, "older.jsonl"), filepath.Join(bucket, "newer.jsonl")
	piWrite(t, older, piFixture(cwd, piID))
	piWrite(t, newer, strings.Replace(piFixture(cwd, piOtherID), "selected", "competing", 1))
	bundle, landed := filepath.Join(bucket, "chosen.bundle"), filepath.Join(bucket, "imported.jsonl")
	if err := a.transfer([]string{"pack", older, bundle}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := a.transfer([]string{"unpack", bundle, piID, cwd, landed}, io.Discard); err != nil {
		t.Fatal(err)
	}
	argv, err := a.launch(exe, cwd, landed, piID)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	env := []string{"PATH=" + filepath.Dir(node) + ":/usr/bin", "HOME=" + home, "PI_OFFLINE=1"}
	version := exec.CommandContext(ctx, unshare, "-Urn", exe, "--version")
	version.Dir, version.Env = cwd, env
	if buf, err := version.Output(); err != nil || strings.TrimSpace(string(buf)) != "1.9.1" {
		t.Fatalf("expected Pi 1.9.1: %q %v", buf, err)
	}
	args := append([]string{"-Urn", argv[0], "--offline", "--no-extensions", "--no-skills", "--no-context-files", "--no-prompt-templates", "--mode", "rpc"}, argv[1:]...)
	cmd := exec.CommandContext(ctx, unshare, args...)
	cmd.Dir, cmd.Env = cwd, env
	cmd.Stdin = strings.NewReader("{\"id\":\"state\",\"type\":\"get_state\"}\n{\"id\":\"history\",\"type\":\"get_messages\"}\n")
	buf, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(buf))
	var stateOK, historyOK bool
	for {
		var event struct {
			ID      string
			Success bool
			Data    struct {
				SessionFile, SessionID string
				Messages               []struct {
					Content []struct{ Type, Text, Data string }
				}
			}
		}
		err := dec.Decode(&event)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		switch event.ID {
		case "state":
			stateOK = event.Success && event.Data.SessionFile == landed && event.Data.SessionID == piID
		case "history":
			if event.Success && len(event.Data.Messages) == 1 {
				c := event.Data.Messages[0].Content
				historyOK = len(c) == 2 && c[0].Text == "selected" && c[1].Type == "image" && c[1].Data == piPNG
			}
		}
	}
	if !stateOK || !historyOK {
		t.Fatalf("native Pi did not resume transferred UUID, exact path and embedded content: %s", buf)
	}
}
