package sessionmap

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// Only regular files; do not hang inspecting a substituted FIFO or read a
// private key into memory. OpenSSH opens the selected private key itself.
func peerFile(path string, private bool) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err == nil && (!st.Mode().IsRegular() || private && !privateInfo(st)) {
		err = errors.New("expected a regular file with safe ownership and permissions")
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
func peerReadFile(path string, limit int64, private bool) ([]byte, error) {
	f, err := peerFile(path, private)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(b)) > limit {
		return nil, errors.New("oversized peer input")
	}
	return b, err
}
func peerIdentity(path string) error {
	// The private file is reopened by ssh. Require a canonical, operator-only
	// parent so another account cannot replace it between inspection and use.
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	if real != path {
		return errors.New("SSH identity path must be canonical")
	}
	if err := peerSafeAncestors(path); err != nil {
		return err
	}
	if err := peerDirectory(filepath.Dir(path)); err != nil {
		return err
	}
	f, err := peerFile(path, true)
	if err != nil {
		return err
	}
	return f.Close()
}

// Bay, MSB and ssh reopen files by name. A private last component isn't
// enough if somebody else can rename one of its parents. Sticky scratch
// roots are fine when each named child belongs to this operator or root.
func peerSafeAncestors(path string) error {
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		st, err := os.Lstat(dir)
		if err != nil {
			return err
		}
		si, ok := st.Sys().(*syscall.Stat_t)
		if !ok || !st.IsDir() || si.Uid != 0 && si.Uid != uint32(os.Geteuid()) ||
			st.Mode().Perm()&0022 != 0 && st.Mode()&os.ModeSticky == 0 {
			return errors.New("unsafe peer path ancestor")
		}
		if dir == "/" {
			return nil
		}
	}
}
func peerDirectory(path string) error {
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !st.IsDir() || !privateInfo(st) {
		return errors.New("expected an operator-owned private directory")
	}
	return nil
}

type peerBuffer struct{ bytes.Buffer }

func (b *peerBuffer) Write(p []byte) (int, error) {
	if len(p) > 128*1024-b.Len() {
		return 0, errors.New("oversized peer reply")
	}
	return b.Buffer.Write(p)
}

// Avoid bytes.Buffer.ReadFrom bypassing the output cap in os/exec's io.Copy.
func (b *peerBuffer) ReadFrom(r io.Reader) (int64, error) { return io.Copy(struct{ io.Writer }{b}, r) }

type peerSSH struct {
	pin *peerPin
	dir string
}

func newPeerSSH(p *peerPin) (*peerSSH, error) {
	if !p.valid() {
		return nil, errors.New("invalid peer approval")
	}
	if err := peerIdentity(p.Identity); err != nil {
		return nil, err
	}
	st, err := os.Stat("/usr/bin/ssh")
	if err != nil {
		return nil, err
	}
	si, ok := st.Sys().(*syscall.Stat_t)
	if !st.Mode().IsRegular() || !ok || si.Uid != 0 || st.Mode().Perm()&0022 != 0 || st.Mode().Perm()&0111 == 0 {
		return nil, errors.New("expected trusted system OpenSSH at /usr/bin/ssh")
	}
	dir, err := os.MkdirTemp("/tmp", "session-map-peer-")
	if err != nil {
		return nil, err
	}
	s := &peerSSH{p, dir}
	if err = os.WriteFile(filepath.Join(dir, "known_hosts"), []byte("smap-peer ssh-ed25519 "+p.HostKey+"\n"), 0600); err != nil {
		s.close()
		return nil, err
	}
	return s, nil
}
func (s *peerSSH) close() { os.Remove(filepath.Join(s.dir, "known_hosts")); os.Remove(s.dir) }
func (s *peerSSH) command(ctx context.Context, attach bool, vm string) *exec.Cmd {
	p := s.pin
	args := []string{"-F", "/dev/null", "-a", "-x", "-e", "none", "-o", "BatchMode=yes", "-o", "ClearAllForwardings=yes", "-o", "ForwardAgent=no", "-o", "IdentityAgent=none", "-o", "IdentitiesOnly=yes", "-o", "PreferredAuthentications=publickey", "-o", "PubkeyAcceptedAlgorithms=ssh-ed25519", "-o", "HostKeyAlgorithms=ssh-ed25519", "-o", "HostKeyAlias=smap-peer", "-o", "StrictHostKeyChecking=yes", "-o", "GlobalKnownHostsFile=/dev/null", "-o", "UserKnownHostsFile=" + filepath.Join(s.dir, "known_hosts"), "-o", "UpdateHostKeys=no", "-o", "VerifyHostKeyDNS=no", "-o", "CheckHostIP=no", "-o", "ControlMaster=no", "-o", "ControlPath=none", "-o", "PermitLocalCommand=no", "-o", "ProxyCommand=none", "-o", "ConnectTimeout=4", "-o", "ConnectionAttempts=1", "-o", "ServerAliveInterval=10", "-o", "ServerAliveCountMax=2", "-o", "LogLevel=ERROR", "-p", strconv.Itoa(p.Port), "-l", p.User, "-i", p.Identity}
	verb := "inspect"
	if attach {
		args = append(args, "-tt")
		verb = "attach"
	} else {
		args = append(args, "-T", "-n")
	}
	// SSH has a shell string, not argv, on the other end. All variable
	// tokens are canonical slugs, hex, or decimal; paths and hostnames are
	// never remote words. Without the reviewed forced command this is false.
	args = append(args, "--", p.Host, "/bin/false", "session-map-peer-v1", verb, p.ProjectID, p.Owner, strconv.FormatUint(p.Generation, 10))
	if attach {
		args = append(args, vm)
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/ssh", args...)
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C", "TERM=xterm-256color"}
	cmd.WaitDelay = 250 * time.Millisecond
	return cmd
}
