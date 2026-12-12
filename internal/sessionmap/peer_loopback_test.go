package sessionmap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shahzadlone/session-map/internal/nativepeer"
)

// Re-exec the real forced-command adapter; neither the Bay transport nor the
// SSH client/server is a test implementation. The server's forced argv is
// fixed by this test and is not assembled from the client's request.
func init() {
	if len(os.Args) > 1 && os.Args[1] == "--peer-sshd-test-endpoint" {
		if err := peerServe(os.Args[2:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
}

// ABI-looking version strings alone don't qualify a controller for the
// private project lock protocol. Even a still-executable modified release
// must not be used for the guarded operation.
func TestPeerQualifiedExecutables(t *testing.T) {
	bay, msb := os.Getenv("SESSION_MAP_TEST_PEER_BAY"), os.Getenv("SESSION_MAP_TEST_PEER_MSB")
	if bay == "" || msb == "" {
		t.Skip("set the peer drill executable paths to check the qualified releases")
	}
	for _, tc := range []struct {
		path, flag, version string
		release             int
	}{{bay, "version", "0.1.0", nativepeer.BayRelease}, {msb, "--version", "0.8.4", nativepeer.MSBRelease}} {
		f, err := peerExecutable(tc.path, tc.release)
		if err != nil {
			t.Fatalf("release not eligible (%s): %v", filepath.Base(tc.path), err)
		}
		cmd := exec.Command("/proc/self/fd/3", tc.flag)
		cmd.ExtraFiles = []*os.File{f}
		cmd.Dir = peerTempDir(t)
		cmd.Env = []string{"HOME=" + cmd.Dir, "PATH=/usr/bin:/bin"}
		output, err := cmd.Output()
		f.Close()
		if err != nil || !bytes.Contains(output, []byte(tc.version)) {
			t.Fatalf("verified executable fd: %s, %v", output, err)
		}
	}
	altered := filepath.Join(peerTempDir(t), "bay")
	src, err := os.Open(bay)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dst, err := os.OpenFile(altered, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0700)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(dst, src)
	if err == nil {
		_, err = dst.Write([]byte("\n"))
	}
	closeErr := dst.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("copying executable: %v, %v", err, closeErr)
	}
	if f, err := peerExecutable(altered, nativepeer.BayRelease); err == nil {
		f.Close()
		t.Fatal("a changed controller inherited the Bay lock qualification")
	}
}

func TestPeerLoopbackSSH(t *testing.T) {
	bay, msb := os.Getenv("SESSION_MAP_TEST_PEER_BAY"), os.Getenv("SESSION_MAP_TEST_PEER_MSB")
	if bay == "" || msb == "" {
		t.Skip("set SESSION_MAP_TEST_PEER_BAY and SESSION_MAP_TEST_PEER_MSB to trusted absolute paths for the loopback SSH drill")
	}
	if !filepath.IsAbs(bay) || !filepath.IsAbs(msb) {
		t.Fatal("absolute paths required")
	}
	uid, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(uid.HomeDir, "/home/") {
		t.Skip("this SSH isolation drill masks /home; use an ordinary operator account")
	}
	if strings.HasPrefix(bay, "/home/") || strings.HasPrefix(msb, "/home/") {
		t.Fatal("put trusted drill binaries outside the masked personal home")
	}
	dir := peerTempDir(t)
	run := func(env []string, p string, args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, p, args...)
		cmd.Env = env
		cmd.Dir = dir
		b, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v: %s", filepath.Base(p), err, b)
		}
		return strings.TrimSpace(string(b))
	}
	write := func(path string, b []byte) {
		t.Helper()
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	root := filepath.Join(dir, "bay")
	baseEnv := []string{"PATH=/usr/bin:/bin", "LANG=C", "HOME=" + dir}
	env := append([]string{"BAY_HOME=" + root, "BAY_MSB=" + msb}, baseEnv...)
	owner := run(env, bay, "init")
	target := peerTarget{"work", owner, 1}
	if !target.valid() {
		t.Fatal("invalid disposable Bay owner")
	}
	manifest := map[string]any{"version": 1, "id": "work", "vm": "bay-0123456789abcdef0123", "owner": owner, "generation": 1, "phase": "stopped", "memory_mib": 128, "cpus": 1, "image": strings.Repeat("0", 64), "network": "off"}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(root, "projects", "work.json"), raw)
	// Explicitly initialize Bay's *disposable*, empty runtime before the
	// observation. No start/create/open or real operator registry is used.
	x := peerServer{root: root}
	alias := filepath.Dir(x.alias())
	t.Cleanup(func() { os.Remove(filepath.Join(alias, "m")); os.Remove(alias) })
	plan := run(env, bay, "plan", "--json", "work")
	var bp struct{ Runtime, Decision string }
	if json.Unmarshal([]byte(plan), &bp) != nil || bp.Runtime != "missing" || bp.Decision != "blocked" {
		t.Fatal("expected genuinely absent runtime")
	}
	key := filepath.Join(dir, "identity")
	host := filepath.Join(dir, "host")
	for _, f := range []string{key, host} {
		run(baseEnv, "/usr/bin/ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", f)
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	shellWord := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
	forced := shellWord(bin) + " --peer-sshd-test-endpoint --bay " + shellWord(bay) + " --msb " + shellWord(msb) + " --bay-home " + shellWord(root) + " --project work --owner " + owner + " --generation 1"
	conf := filepath.Join(dir, "sshd_config")
	auth := filepath.Join(uid.HomeDir, ".ssh", "authorized_keys")
	write(conf, []byte(fmt.Sprintf("HostKey %s\nAuthorizedKeysFile .ssh/authorized_keys\nStrictModes yes\nUsePAM no\nPasswordAuthentication no\nKbdInteractiveAuthentication no\nPubkeyAuthentication yes\nDisableForwarding yes\nPermitUserRC no\nPermitUserEnvironment no\nForceCommand %s\nLogLevel INFO\n", host, forced)))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	serveOne := func() <-chan error {
		ch := make(chan error, 1)
		go func() {
			conn, err := ln.Accept()
			if err != nil {
				ch <- err
				return
			}
			f, err := conn.(*net.TCPConn).File()
			conn.Close()
			if err != nil {
				ch <- err
				return
			}
			defer f.Close()
			// Use a new, operator-owned root. Host root appears as nobody in
			// a rootless user namespace; MSB rightly rejects that ancestor.
			// Only this already-accepted loopback socket can leave the netns.
			ns := []string{"--die-with-parent", "--unshare-net", "--unshare-pid", "--perms", "01777", "--dir", "/tmp"}
			for _, path := range []string{"/usr", "/bin", "/lib", "/lib64", "/etc", "/var/empty", bin, bay, msb, filepath.Join(filepath.Dir(msb), "libkrunfw.so.5.6.1"), alias} {
				ns = append(ns, "--ro-bind", path, path)
			}
			// In a single-UID/GID namespace there is no host tty group to
			// chown a PTY to. Let sshd use the existing user's primary gid.
			ns = append(ns, "--tmpfs", "/etc/ssh", "--dir", filepath.Dir(auth), "--ro-bind", key+".pub", auth, "--bind", dir, dir, "--dev", "/dev", "--ro-bind", "/dev/null", "/etc/group", "--proc", "/proc", "--", "/usr/bin/sshd", "-i", "-e", "-f", conf)
			c := exec.CommandContext(ctx, "/usr/bin/bwrap", ns...)
			c.Env = baseEnv
			c.Dir = dir
			c.Stdin, c.Stdout = f, f
			var diagnostics bytes.Buffer
			c.Stderr = &diagnostics
			err = c.Run()
			if err != nil {
				err = fmt.Errorf("sshd: %w: %s", err, diagnostics.String())
			}
			ch <- err
		}()
		return ch
	}
	s := sandbox(t)
	var added bytes.Buffer
	if err := s.command("add", []string{"bay", "peer", "work"}, &added); err != nil {
		t.Fatal(err)
	}
	id := strings.TrimSpace(added.String())
	args := []string{"bind", "--host", "127.0.0.1", "--port", strconv.Itoa(port), "--user", uid.Username, "--host-key", host + ".pub", "--identity", key, "--project", "work", "--owner", owner, "--generation", "1", id}
	if err := s.peerCommand(args, io.Discard); err != nil {
		t.Fatal(err)
	}
	inspect := func(expect bool, want string) {
		t.Helper()
		done := serveOne()
		var o bytes.Buffer
		err := s.peerCommand([]string{"inspect", id}, &o)
		var sshErr error
		select {
		case sshErr = <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("isolated sshd did not finish")
		}
		if (err == nil) != expect {
			t.Fatalf("inspection: %v, %s, %v", err, o.String(), sshErr)
		}
		var p peerObservation
		if json.Unmarshal(o.Bytes(), &p) != nil || p.State != want || p.ObservedAt.IsZero() {
			t.Fatalf("peer observation %s, %v, %v", o.String(), err, sshErr)
		}
	}
	inspect(true, "blocked")

	// Behind the SSH PTY, even a client that skips inspection and requests
	// this exact registered VM cannot turn a missing runtime into an open.
	pin, err := s.readPeer(id)
	if err != nil || pin == nil {
		t.Fatalf("private approval: %v", err)
	}
	transport, err := newPeerSSH(pin)
	if err != nil {
		t.Fatal(err)
	}
	defer transport.close()
	done := serveOne()
	deadline, stop := context.WithTimeout(ctx, 8*time.Second)
	defer stop()
	refusal, attachErr := transport.command(deadline, true, "bay-0123456789abcdef0123").CombinedOutput()
	select {
	case sshErr := <-done:
		if attachErr == nil || !bytes.Contains(refusal, []byte("peer refused")) {
			t.Fatalf("missing VM attach did not reach the guarded PTY refusal: %v %q (%v)", attachErr, refusal, sshErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("guarded PTY did not close")
	}
	manifest["generation"] = 2
	raw, _ = json.Marshal(manifest)
	write(filepath.Join(root, "projects", "work.json"), raw)
	inspect(false, "pin-mismatch")
	// The same SSH server now presents a different key from the one approved
	// by the client. It must not replace evidence with a successful report.
	if err := os.Remove(host); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(host + ".pub"); err != nil {
		t.Fatal(err)
	}
	run(baseEnv, "/usr/bin/ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", host)
	inspect(false, "unavailable")
	if err := ln.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		t.Fatal(err)
	}
	var o bytes.Buffer
	if err := s.peerCommand([]string{"refresh", id}, &o); err == nil {
		t.Fatal("no server accepted as healthy")
	}
	var p peerObservation
	if json.Unmarshal(o.Bytes(), &p) != nil || p.State != peerStates[nativepeer.Unavailable] {
		t.Fatal("missing server did not invalidate observation")
	}
}
