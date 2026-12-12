package sessionmap

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/shahzadlone/session-map/internal/nativetransfer"
)

// Produced with Bay's testWire: authenticated inventory and deliberately
// non-bootable synthetic image/snapshot, no user content or registry.
const transferFixture = "QkFZLVhGRVIBmfAkWiy2uXJ5gFV9Prrz6UeYbgdNO1HemmvZJlx9qFQAAAMYe2u+nwZs4FsquUOrnAAny4mYXJOndbUfTHGTAoV2OcaRB65lNs9s6ZCrfrr725Mp8CHiU27om3BHOoVbd27L0uyNJGYZuIzP5AlIBR9L2I7z3pVrEDFEw2l9mdYoYPR+ceBuwMe1Zv3K9THx7haeXXTIVjo6QZeNICG/kDoC+Vk51p36/4zTN3T8he55nmafCLKKxeYfymRLyRjAHrFdps2gpySpz9XMb6661iJEbMyrIRya2j8sCRZ2kTLubtTFWtCwbNjdCCk32KdK/JS/4PcIwKeWh129Vk7HS7WOVrCphMH7wvOuntG3JXwoPesdn5tNXoWqqFkhJOcUxrk0sDE5oKYrUWtqvrDISFQsW2FYfi8k/47Dk53bhopYzc3hUY9fdKzyBIzaK0GYAZ4J4FspfH9yxkYO5GV7B98i+iA1TvM1VekhWkDalSiQp2snMcln+B8HQD+ompkCKg+J2mkikzcuGQZrXNCqL7D5UbyIHEvK2OIsUjSZWdxXgIEwG11pfSU1o8XJJ7bn4x1z9yMIMeUJW8UTKoqeqs8U7P7h+EfLgreh9VOxC6zFIvku1UoRE3xEVM2Oh+kKDvVJak1v0Q2Tx9BKqtpScAS3Mxcv509j2Bd4N3n3/DcnM6cnsi8y3YUKhGC8etFrxk/fH8x43aC5JN8njsRwgj2N895pFs3ASePrcPQXGRSeFucF2QkIpmDnzwU+pQuXCEnrJwgEGzyMJg5T0dE3AfBLXAYu9MHwf2D1/rtmzmRR28N9rqrZte11P60vjZ9K5v7hc2uY94APsuGHUyrhUD/DOXzNO3OgizFk/fiWPFkWJVdJGFAMYjAjUglk1uDwJN13TeP9ynzMZmCWTiDA+CVquw9hsXX9MIVpXjmL2Kfdy6sq4RvoCEmxKWG/jablkgypGFVIum0s1N532wTVfnpkWVTxTXvrydtIHK5XYLpx0beTR1kp3XAhVOl35nYIsMx27Xv7S5CbjSysPjSOyGvevRlrMbkbrCtu3YGOs2tOz7BvYSurP+3v0sqKJ2noYKjKaCE6sEBCwQ3P6hxfJGahqOYBqmrFZjJl9QAAAADBkZf+EI63J5VBVhwhbUJR"

func TestTransferPinsMutableInputs(t *testing.T) {
	d := t.TempDir()
	x := coldTransfer{ctx: context.Background(), keyFile: filepath.Join(d, "selected-key"), plan: transferPlan{Archive: filepath.Join(d, "selected-archive")}}
	defer x.close()
	key := bytes.Repeat([]byte{11}, 32)
	put := func(p string, b []byte) {
		t.Helper()
		if e := os.WriteFile(p, b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	put(x.keyFile, key)
	put(x.plan.Archive, []byte("reviewed bytes"))
	if e := x.pinKey(); e != nil {
		t.Fatal(e)
	}
	if e := x.pinArchive(); e != nil {
		t.Fatal(e)
	}
	put(x.keyFile, bytes.Repeat([]byte{3}, 32))
	put(x.plan.Archive, []byte("untrusted edit"))
	for path, want := range map[string][]byte{x.copyPath: []byte("reviewed bytes"), filepath.Join(x.keyDir, "key"): key} {
		got, e := os.ReadFile(path)
		if e != nil || !bytes.Equal(got, want) {
			t.Fatalf("changed input reached stage: %v", e)
		}
	}
	if e := os.Chmod(x.keyFile, 0644); e != nil {
		t.Fatal(e)
	}
	if x.pinKey() == nil {
		t.Fatal("accepted group-readable key")
	}
	link := filepath.Join(d, "link")
	if e := os.Symlink(x.plan.Archive, link); e != nil {
		t.Fatal(e)
	}
	x.plan.Archive = link
	if x.pinArchive() == nil {
		t.Fatal("followed archive symlink")
	}
}

func TestTransferInterruptedSnapshotCleansStaging(t *testing.T) {
	d := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	x := coldTransfer{ctx: ctx, keyFile: filepath.Join(d, "key"), plan: transferPlan{Archive: filepath.Join(d, "archive")}}
	for name, data := range map[string][]byte{x.keyFile: bytes.Repeat([]byte{1}, 32), x.plan.Archive: []byte("selected ciphertext")} {
		if err := os.WriteFile(name, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	err := func() error {
		defer x.close()
		if err := x.pinKey(); err != nil {
			return err
		}
		cancel()
		return x.pinArchive()
	}()
	if err != context.Canceled {
		t.Fatalf("wanted canceled snapshot, got %v", err)
	}
	for _, dir := range []string{x.stage, x.keyDir} {
		if dir == "" {
			t.Fatal("no transfer staging created")
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatal("canceled transfer left staged input", err)
		}
	}
}

func TestTransferMoveFence(t *testing.T) {
	if nativetransfer.Source(2, "stopped", "", "", "alpha", "alpha", "alpha") || nativetransfer.Source(2, "retired", "", "old", "source", "source", "new") || !nativetransfer.Source(2, "retired", "", "old", "source", "source", "old") {
		t.Fatal("move can target wrong owner")
	}
	if nativetransfer.Accept(5, "move", true, "new", "new", "other") || nativetransfer.Accept(5, "backup", true, "", "new", "new") || !nativetransfer.Accept(5, "move", true, "new", "new", "new") {
		t.Fatal("destination fence not enforced")
	}
}

func TestTransferRouting(t *testing.T) {
	s := sandbox(t)
	grp := run(t, s, "add", "group", "Library")
	leaf := run(t, s, "add", "--parent", grp, "bay", "First", "alpha")
	run(t, s, "add", "local", "Not portable")
	x := coldTransfer{store: s, plan: transferPlan{Projects: []string{"alpha", "other"}, Targets: []string{"new-alpha", "new-other"}, Registry: strings.Repeat("a", 32), MapOut: filepath.Join(t.TempDir(), "new.json")}}
	defer x.close()
	if e := x.routeMap(); e != nil {
		t.Fatal(e)
	}
	if e := publish(x.fdPath, x.routed, true); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(x.plan.MapOut)
	if e != nil || sumTransfer(raw) != x.plan.MapDigest {
		t.Fatal("review differs from published map", e)
	}
	var got tree
	if e = json.Unmarshal(raw, &got); e != nil || len(got.Entries) != 3 || got.Entries[1] != (entry{ID: leaf, Name: "First", Parent: grp, Kind: "bay", Bay: "new-alpha"}) || got.Entries[2].Bay != "new-other" {
		t.Fatalf("unexpected routing %s", raw)
	}
}

func TestTransferRealBay(t *testing.T) {
	bay := os.Getenv("SESSION_MAP_TEST_BAY")
	if bay == "" {
		t.Skip("set SESSION_MAP_TEST_BAY to installed Bay executable")
	}
	s := sandbox(t)
	d := t.TempDir()
	t.Setenv("HOME", d)
	t.Setenv("BAY_HOME", filepath.Join(d, "registry"))
	t.Setenv("BAY_MSB", "/nonexistent/synthetic-no-backend")
	t.Setenv("SESSION_MAP_BAY", bay)
	key, arch, dest := filepath.Join(d, "operator-key"), filepath.Join(d, "fixture.bay"), filepath.Join(d, "new-map")
	wire, e := base64.StdEncoding.DecodeString(transferFixture)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(key, bytes.Repeat([]byte{11}, 32), 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(arch, wire, 0600); e != nil {
		t.Fatal(e)
	}
	args := []string{"plan", "fork", "--key-file", key, "--projects", "alpha", "--archive", arch, "--fork", "forked", "--map-out", dest}
	var out bytes.Buffer
	if e = s.transferCommand(args, &out); e == nil || !strings.Contains(e.Error(), "bay init") {
		t.Fatal("transfer failed to refuse missing registry", e)
	}
	if _, e = os.Lstat(os.Getenv("BAY_HOME")); !os.IsNotExist(e) {
		t.Fatal("plan created a registry", e)
	}
	if e = exec.Command(bay, "init").Run(); e != nil {
		t.Fatal(e)
	}
	if e = s.transferCommand(args, &out); e != nil {
		t.Fatal(e)
	}
	var got struct {
		Plan    transferPlan
		Confirm string `json:"confirm_sha256"`
	}
	if e = json.Unmarshal(out.Bytes(), &got); e != nil || strings.Contains(out.String(), key) || got.Plan.ArchiveDigest != sumTransfer(wire) || !slices.Equal(got.Plan.Targets, []string{"forked"}) {
		t.Fatal("incorrect or disclosive review", e)
	}
	before, e := os.ReadFile(s.path)
	if e != nil {
		t.Fatal(e)
	}
	args[0] = "apply"
	args = append(args, "--confirm", got.Confirm)
	args[9] = "different"
	if e = s.transferCommand(args, &out); e == nil || !strings.Contains(e.Error(), "digest") {
		t.Fatal("changed reviewed target accepted", e)
	}
	args[9] = "forked"
	if e = s.transferCommand(args, &out); e == nil || !strings.Contains(e.Error(), "Bay import failed") {
		t.Fatal("invalid synthetic snapshot was imported, or review never reached Bay", e)
	}
	if _, e = os.Lstat(dest); !os.IsNotExist(e) {
		t.Fatal("map published on import failure", e)
	}
	after, e := os.ReadFile(s.path)
	if e != nil || !bytes.Equal(after, before) {
		t.Fatal("template mutated", e)
	}
	args[0] = "plan"
	args = args[:len(args)-2]
	wire[len(wire)-1] ^= 1
	if e = os.WriteFile(arch, wire, 0600); e != nil {
		t.Fatal(e)
	}
	if e = s.transferCommand(args, &out); e == nil || !strings.Contains(e.Error(), "Bay verify failed") {
		t.Fatal("corrupt terminator accepted", e)
	}
}
