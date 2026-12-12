package sessionmap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// A binding chooses a local engine and store once. Neither portable map data nor
// the environment of a later picker supplies a socket, executable, or store.
type podmanClient struct {
	Path   string `json:"path"`
	FileID string `json:"file_id"`
	Home   string `json:"home"`
	Config string `json:"config_home"`
	Data   string `json:"data_home"`
	Run    string `json:"runtime_dir"`
	Hooks  string `json:"empty_hooks_dir"`
}

type podmanDirectory struct {
	Path   string `json:"path"`
	FileID string `json:"file_id"`
}

func (d podmanDirectory) valid() bool { return absoluteDirName(d.Path) && d.FileID != "" }
func (d podmanDirectory) check() error {
	id, err := canonicalDirID(d.Path)
	if err != nil {
		return fmt.Errorf("approved container storage is unavailable: %w", err)
	}
	if id != d.FileID {
		return errors.New("approved container storage was replaced; review and rebind")
	}
	return nil
}

type containerApproval struct {
	Client      podmanClient    `json:"podman"`
	ID          string          `json:"container_id"`
	Volume      string          `json:"volume"`
	Destination string          `json:"destination"`
	Identity    string          `json:"identity_sha256"`
	VolumeDir   podmanDirectory `json:"volume_directory"`
	LayerDir    podmanDirectory `json:"layer_directory"`
}

func (a *containerApproval) containerID() string { return a.ID }
func (a *containerApproval) valid() bool {
	return a != nil && a.Client.valid() && digestPattern.MatchString(a.ID) && volumeName.MatchString(a.Volume) && guestVolumePath(a.Destination) && digestPattern.MatchString(a.Identity) && a.VolumeDir.valid() && a.LayerDir.valid()
}

func absoluteDirName(p string) bool { return p != "/" && filepath.IsAbs(p) && filepath.Clean(p) == p }
func (p podmanClient) valid() bool {
	return absoluteDirName(p.Path) && p.FileID != "" && absoluteDirName(p.Home) && absoluteDirName(p.Config) && absoluteDirName(p.Data) && absoluteDirName(p.Run) && absoluteDirName(p.Hooks)
}

func podmanFileID(path string) (string, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return "", fmt.Errorf("inspect local Podman executable: %w", err)
	}
	s := fi.Sys().(*syscall.Stat_t)
	if !fi.Mode().IsRegular() || fi.Mode().Perm()&0022 != 0 || (s.Uid != 0 && s.Uid != uint32(os.Geteuid())) || syscall.Access(path, 1) != nil {
		return "", errors.New("Podman must be an operator- or root-owned executable, not writable by others")
	}
	return fmt.Sprintf("%d:%d:%d:%d", s.Dev, s.Ino, s.Ctim.Sec, s.Ctim.Nsec), nil
}

func (s store) newPodmanClient(path string) (podmanClient, error) {
	var p podmanClient
	if !absoluteDirName(path) {
		return p, errors.New("Podman requires an explicit absolute executable path")
	}
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return p, err
	}
	p.Path = path
	p.FileID, err = podmanFileID(path)
	if err != nil {
		return p, err
	}
	p.Home, err = os.UserHomeDir()
	if err != nil {
		return p, err
	}
	p.Config, err = os.UserConfigDir()
	if err != nil {
		return p, err
	}
	p.Data = os.Getenv("XDG_DATA_HOME")
	if p.Data == "" {
		p.Data = filepath.Join(p.Home, ".local/share")
	}
	p.Run = os.Getenv("XDG_RUNTIME_DIR")
	if p.Run == "" {
		p.Run = filepath.Join("/run/user", strconv.Itoa(os.Geteuid()))
	}
	// Disable startup-time subscription mounts and OCI hooks rather than
	// assuming an old stopped container's last spec can predict today's defaults.
	p.Hooks = filepath.Join(s.private, "empty-podman-hooks")
	if err := s.checkPrivate(true); err != nil {
		return p, err
	}
	if err := os.Mkdir(p.Hooks, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return p, err
	}
	if !p.valid() {
		return p, errors.New("Podman requires absolute home, config, data and runtime paths")
	}
	return p, nil
}

func (p podmanClient) env() []string {
	return []string{"PATH=/usr/bin:/bin", "HOME=" + p.Home, "XDG_CONFIG_HOME=" + p.Config, "XDG_DATA_HOME=" + p.Data, "XDG_RUNTIME_DIR=" + p.Run}
}

func (p podmanClient) podmanArgs(args ...string) []string {
	return append([]string{"--remote=false", "--default-mounts-file=/dev/null", "--hooks-dir=" + p.Hooks}, args...)
}

func (p podmanClient) checkHooks() error {
	st, err := os.Lstat(p.Hooks)
	if err != nil {
		return err
	}
	if !st.IsDir() || !privateInfo(st) {
		return errors.New("untrusted Podman hooks directory")
	}
	d, err := os.Open(p.Hooks)
	if err != nil {
		return err
	}
	defer d.Close()
	if _, err = d.Readdirnames(1); err != io.EOF {
		return errors.New("Podman hooks directory must be empty")
	}
	return nil
}

func (p podmanClient) inspectJSON(dst any, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, p.Path, p.podmanArgs(args...)...)
	cmd.Env = p.env()
	cmd.Dir = "/"
	cmd.WaitDelay = 200 * time.Millisecond
	var output cappedOutput
	cmd.Stdout = &output
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("local Podman %s inspection unavailable: %w", args[0], err)
	}
	if err := json.Unmarshal(output.buf.Bytes(), dst); err != nil {
		return fmt.Errorf("invalid Podman %s inspection: %w", args[0], err)
	}
	return nil
}

type containerReview struct {
	Kind        string   `json:"kind"`
	ID          string   `json:"container_id"`
	Image       string   `json:"image_id"`
	Volume      string   `json:"volume"`
	Destination string   `json:"destination"`
	Cwd         string   `json:"guest_cwd"`
	Argv        []string `json:"primary_argv"`
	Status      string   `json:"status"`
	Action      string   `json:"action"`
}

func (p podmanClient) inspect(id string) (containerApproval, containerReview, error) {
	var a containerApproval
	var r containerReview
	if os.Geteuid() == 0 {
		return a, r, errors.New("rootless Podman requires a non-root operator")
	}
	if !digestPattern.MatchString(id) {
		return a, r, errors.New("expected the full 64-character lowercase container ID (not a name or image)")
	}
	fileID, err := podmanFileID(p.Path)
	if err != nil {
		return a, r, err
	}
	if fileID != p.FileID {
		return a, r, errors.New("Podman executable changed; review and rebind")
	}
	if err := p.checkHooks(); err != nil {
		return a, r, err
	}
	var info podmanInfo
	if err := p.inspectJSON(&info, "info", "--format", "json"); err != nil {
		return a, r, err
	}
	if err := info.check(); err != nil {
		return a, r, err
	}
	var containers []podmanContainer
	if err := p.inspectJSON(&containers, "container", "inspect", id); err != nil {
		return a, r, err
	}
	if len(containers) != 1 || containers[0].ID != id {
		return a, r, errors.New("Podman did not report the exact container ID")
	}
	c := &containers[0]
	if err := c.check(); err != nil {
		return a, r, err
	}
	var vols []podmanVolume
	if err := p.inspectJSON(&vols, "volume", "inspect", c.Mounts[0].Name); err != nil {
		return a, r, err
	}
	if len(vols) != 1 {
		return a, r, errors.New("persistent volume missing or ambiguous")
	}
	return verifyContainer(p, info, c, vols[0])
}

func (a *containerApproval) review() (containerReview, error) {
	if !a.valid() {
		return containerReview{}, errors.New("container has no machine-local approval")
	}
	// Even "podman info" can initialize an absent store. Check the pinned
	// directories without invoking a runtime before inspecting that store.
	if err := a.VolumeDir.check(); err != nil {
		return containerReview{}, err
	}
	if err := a.LayerDir.check(); err != nil {
		return containerReview{}, err
	}
	now, r, err := a.Client.inspect(a.ID)
	if err != nil {
		return r, err
	}
	if now != *a {
		return r, errors.New("container configuration or persistent storage changed; review and rebind")
	}
	return r, nil
}

func (r containerReview) launchArgs() []string {
	if r.Status == "running" {
		return []string{"container", "attach", r.ID}
	}
	return []string{"container", "start", "--attach", "--interactive", r.ID}
}

func launchContainer(e entry, a *containerApproval) error {
	if e.Kind != "container" {
		return errors.New("not a container entry")
	}
	r, err := a.review()
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "ROOTLESS CONTAINER (shared host kernel): %s %s, volume %q at %q\n", r.Action, r.ID, r.Volume, r.Destination)
	if err := os.Chdir("/"); err != nil {
		return err
	}
	return syscall.Exec(a.Client.Path, append([]string{a.Client.Path}, a.Client.podmanArgs(r.launchArgs()...)...), a.Client.env())
}

func (s store) containerCommand(args []string, out io.Writer) error {
	usage := errors.New("usage: container bind [--podman /absolute/podman] ENTRY FULL_ID | container inspect ENTRY | container open --reviewed ENTRY")
	if len(args) < 2 {
		return usage
	}
	op, args := args[0], args[1:]
	podman := "/usr/bin/podman"
	switch op {
	case "bind":
		f := flags("container bind")
		f.StringVar(&podman, "podman", podman, "trusted local Podman executable")
		if err := f.Parse(args); err != nil {
			return err
		}
		args = f.Args()
		if len(args) != 2 {
			return usage
		}
	case "inspect":
		if len(args) != 1 {
			return usage
		}
	case "open":
		if len(args) != 2 || args[0] != "--reviewed" {
			return usage
		}
		args = args[1:]
	default:
		return usage
	}
	return s.locked(func() error {
		t, err := s.load()
		if err != nil {
			return err
		}
		i := t.index(args[0])
		if i < 0 || t.Entries[i].Kind != "container" {
			return errors.New("expected a container entry ID")
		}
		b, err := s.bindings()
		if err != nil {
			return err
		}
		a := b[args[0]].Container
		var r containerReview
		switch op {
		case "open":
			return launchContainer(t.Entries[i], a)
		case "inspect":
			r, err = a.review()
		case "bind":
			p, err := s.newPodmanClient(podman)
			if err != nil {
				return err
			}
			approval, review, err := p.inspect(args[1])
			if err != nil {
				return err
			}
			b[args[0]] = binding{Container: &approval}
			if err = s.saveBindings(b); err != nil {
				return err
			}
			r = review
		}
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(r)
	})
}
