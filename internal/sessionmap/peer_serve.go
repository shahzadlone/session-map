package sessionmap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/shahzadlone/session-map/internal/nativepeer"
)

// Only the remote operator supplies these paths, in an SSH forced command.
// No remote command, map entry, origin, guest response or inherited PATH can
// select the Bay registry, a runtime executable, a guest command, or argv.
type peerServer struct {
	peerTarget
	root, bay, msb, fw, wantedVM string
	original                     peerManifest
	wire                         peerWire
	lock                         *os.File
	out                          io.Writer
}
type peerManifest struct {
	Version                                   int
	ID, VM, Owner, Phase, Parent, Destination string
	Generation                                uint64
}

func peerExecutable(path string, release int) (*os.File, error) {
	f, err := peerFile(path, false)
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	_, err = io.Copy(h, f)
	if err == nil && !nativepeer.Qualified(release, hex.EncodeToString(h.Sum(nil))) {
		err = errors.New("unsupported guarded attachment executable")
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func peerServe(args []string, out io.Writer) error {
	x := &peerServer{out: out}
	fs := flags("peer serve")
	fs.StringVar(&x.ProjectID, "project", "", "")
	fs.StringVar(&x.Owner, "owner", "", "")
	gen := fs.String("generation", "", "")
	fs.StringVar(&x.root, "bay-home", "", "")
	fs.StringVar(&x.bay, "bay", "", "")
	fs.StringVar(&x.msb, "msb", "", "")
	fs.StringVar(&x.fw, "firmware", "", "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	x.Generation, _ = strconv.ParseUint(*gen, 10, 64)
	if fs.NArg() != 0 || !x.valid() || strconv.FormatUint(x.Generation, 10) != *gen || !filepath.IsAbs(x.root) || !filepath.IsAbs(x.msb) || !filepath.IsAbs(x.bay) || x.fw != "" && !filepath.IsAbs(x.fw) {
		return errors.New("peer serve requires operator-configured --bay-home, --bay, --msb, --project, --owner and --generation")
	}
	// Never interpret SSH_ORIGINAL_COMMAND as shell. It must be the complete
	// protocol message for THIS key's configured target, without extra words.
	request := os.Getenv("SSH_ORIGINAL_COMMAND")
	prefix := "/bin/false session-map-peer-v1 "
	target := x.ProjectID + " " + x.Owner + " " + *gen
	attach := request != prefix+"inspect "+target
	if attach {
		var ok bool
		x.wantedVM, ok = strings.CutPrefix(request, prefix+"attach "+target+" ")
		if !ok || !peerVM(x.wantedVM) || !peerTTY(out) {
			return errors.New("unrecognized or non-terminal peer request")
		}
	}
	x.wire = peerWire{Version: 1, peerTarget: x.peerTarget, State: nativepeer.Unavailable}
	defer func() {
		if x.lock != nil {
			x.lock.Close()
		}
	}()
	if err := nativepeer.Serve(attach, x.effect); err != nil {
		return errors.New("peer refused: unavailable, changed, busy, or not a verified running terminal")
	}
	return nil
}
func (x *peerServer) alias() string {
	h := sha256.Sum256([]byte(fmt.Sprintf("%d:%s", os.Geteuid(), x.root)))
	return fmt.Sprintf("/tmp/b%x/m", h[:8])
}
func (x *peerServer) registration() (peerManifest, int, error) {
	var m peerManifest
	// In particular, do not invoke Bay on a missing registry: bay plan is a
	// read operation on enrolled projects but Bay can initialize a new home.
	real, err := filepath.EvalSymlinks(x.root)
	if err != nil || real != x.root {
		return m, 0, errors.New("registry absent or not canonical")
	}
	if err := peerSafeAncestors(x.root); err != nil {
		return m, 0, err
	}
	for _, dir := range []string{x.root, filepath.Join(x.root, "projects"), filepath.Join(x.root, "locks")} {
		if err := peerDirectory(dir); err != nil {
			return m, 0, err
		}
	}
	owner, err := peerReadFile(filepath.Join(x.root, "owner"), 64, true)
	if err != nil {
		return m, 0, err
	}
	if string(owner) != x.Owner+"\n" {
		return m, nativepeer.Mismatch, nil
	}
	b, err := peerReadFile(filepath.Join(x.root, "projects", x.ProjectID+".json"), 1<<20, true)
	if err != nil {
		return m, 0, err
	}
	if err = json.Unmarshal(b, &m); err != nil {
		return m, 0, err
	}
	if m.Version != 1 || !peerVM(m.VM) {
		return m, nativepeer.Unavailable, nil
	}
	if m.ID != x.ProjectID || m.Owner != x.Owner || m.Generation != x.Generation || x.wantedVM != "" && m.VM != x.wantedVM {
		return m, nativepeer.Mismatch, nil
	}
	if m.Parent != "" || m.Destination != "" {
		return m, nativepeer.Blocked, nil
	}
	if _, err = os.Lstat(filepath.Join(x.root, "projects", x.ProjectID+".swap")); !errors.Is(err, os.ErrNotExist) {
		return m, nativepeer.Blocked, nil
	}
	return m, nativepeer.Running, nil // identity passed, not proof of liveness
}
func (x *peerServer) layout() error {
	base := filepath.Join(x.root, "runtime")
	for _, d := range []string{base, filepath.Join(base, "home"), filepath.Join(base, "tmp"), filepath.Join(base, "lib"), filepath.Join(base, "images"), filepath.Join(x.root, "images"), filepath.Dir(x.alias())} {
		if err := peerDirectory(d); err != nil {
			return err
		}
	}
	alias, err := os.Readlink(x.alias())
	if err != nil || alias != base {
		return errors.New("Bay runtime alias missing or changed")
	}
	fw := x.fw
	if fw == "" {
		fw = filepath.Join(filepath.Dir(x.msb), "libkrunfw.so.5.6.1")
	}
	for _, path := range []string{x.bay, x.msb, fw} {
		if filepath.Clean(path) != path || !filepath.IsAbs(path) {
			return errors.New("noncanonical peer runtime path")
		}
		if err := peerSafeAncestors(path); err != nil {
			return err
		}
		st, err := os.Lstat(path)
		if err != nil {
			return err
		}
		si, ok := st.Sys().(*syscall.Stat_t)
		if !ok || !st.Mode().IsRegular() || st.Mode().Perm()&0022 != 0 || si.Uid != 0 && si.Uid != uint32(os.Geteuid()) {
			return errors.New("unsafe peer runtime installation")
		}
	}
	for name, want := range map[string]string{"libkrunfw.so.5": fw, "libkrunfw.so": "libkrunfw.so.5"} {
		v, err := os.Readlink(filepath.Join(base, "lib", name))
		if err != nil || v != want {
			return errors.New("Bay runtime link missing or changed")
		}
	}
	return nil
}
func (x *peerServer) plan() int {
	// A successful versioned plan already validates the project through Bay's
	// own loader and checks the pinned executable/firmware and runtime state.
	if err := x.layout(); err != nil {
		return nativepeer.Unavailable
	}
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, x.bay, "plan", "--json", x.ProjectID)
	if x.wantedVM != "" {
		// Only this qualified controller uses the flock contract that fences
		// the final operation. Run the fd whose bytes we checked.
		f, err := peerExecutable(x.bay, nativepeer.BayRelease)
		if err != nil {
			return nativepeer.Unavailable
		}
		defer f.Close()
		cmd.Path, cmd.ExtraFiles = "/proc/self/fd/3", []*os.File{f}
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if err == syscall.ESRCH {
			return os.ErrProcessDone
		}
		return err
	}
	cmd.Dir = x.root
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C", "HOME=" + filepath.Join(x.root, "runtime", "home"), "BAY_HOME=" + x.root, "BAY_MSB=" + x.msb}
	if x.fw != "" {
		cmd.Env = append(cmd.Env, "BAY_MSB_FIRMWARE="+x.fw)
	}
	var buf peerBuffer
	cmd.Stdout = &buf
	cmd.WaitDelay = 200 * time.Millisecond
	var p struct {
		Version                             int
		ID, Owner, Phase, Runtime, Decision string
		Generation                          uint64
	}
	if err := cmd.Run(); err != nil {
		return nativepeer.Unavailable
	}
	if err := json.Unmarshal(buf.Bytes(), &p); err != nil {
		return nativepeer.Unavailable
	}
	return nativepeer.State(p.Version, p.ID == x.ProjectID && p.Owner == x.Owner && p.Phase == x.original.Phase, p.Generation, x.Generation, p.Runtime, p.Phase, p.Decision)
}
func (x *peerServer) projectLock() (*os.File, error) {
	return peerFile(filepath.Join(x.root, "locks", x.ProjectID+".lock"), true)
}
func (x *peerServer) effect(op int) (int, error) {
	switch op {
	case nativepeer.Registration:
		m, state, err := x.registration()
		x.original = m
		x.wire.State = state
		if err != nil {
			x.wire.State = nativepeer.Unavailable
		}
		return 1, nil
	case nativepeer.Plan:
		if x.wire.State == nativepeer.Running {
			f, err := x.projectLock()
			if err != nil {
				x.wire.State = nativepeer.Unavailable
			} else {
				f.Close()
				x.wire.State = x.plan()
			}
		}
		return x.wire.State, nil
	case nativepeer.Fence:
		f, err := x.projectLock()
		if err == nil {
			x.lock = f
			err = syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
		}
		if err != nil {
			x.wire.State = nativepeer.Unavailable
			return x.wire.State, nil
		}
		m, state, err := x.registration()
		if err != nil {
			state = nativepeer.Unavailable
		}
		if state == nativepeer.Running && m != x.original {
			state = nativepeer.Mismatch
		}
		if state != nativepeer.Running {
			x.wire.State = state
		} else if x.wire.State == nativepeer.Running {
			x.wire.VM = m.VM
		}
		return state, nil
	case nativepeer.Reply:
		return 1, json.NewEncoder(x.out).Encode(x.wire)
	case nativepeer.Enter:
		return 1, x.enter()
	}
	return 0, errors.New("unknown peer server effect")
}
func (x *peerServer) enter() error {
	// Use the verified runtime's documented running-only exec, NOT bay exec
	// (boots a stopped VM), nor bay-guest attach (mode none creates a shell).
	// Recheck the executable that will actually be run, not just its pathname.
	if x.lock == nil || x.wire.State != nativepeer.Running || x.wire.VM != x.wantedVM {
		return errors.New("missing live attachment fence")
	}
	if err := x.layout(); err != nil {
		return err
	}
	f, err := peerExecutable(x.msb, nativepeer.MSBRelease)
	if err != nil {
		return err
	}
	defer f.Close()
	base := filepath.Join(x.root, "runtime")
	cmd := exec.Command("/proc/self/fd/3", "--local", "exec", "--tty", x.wire.VM, "--", "/usr/local/bin/bay-guest", "exec", "--", "/usr/bin/tmux", "-N", "-S", "/home/dev/.bay/tmux.sock", "-f", "/dev/null", "attach-session", "-t", "=bay")
	cmd.ExtraFiles = []*os.File{f}
	cmd.Dir = filepath.Join(base, "home")
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8", "TERM=xterm-256color", "HOME=" + cmd.Dir, "MSB_HOME=" + x.alias(), "TMPDIR=" + filepath.Join(base, "tmp")}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, x.out, os.Stderr
	return cmd.Run()
}
