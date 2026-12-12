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

	"github.com/shahzadlone/session-map/internal/nativecontainer"
	"github.com/shahzadlone/session-map/internal/nativetree"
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

func (d podmanDirectory) valid() bool { return nativecontainer.AbsoluteDir(d.Path) && d.FileID != "" }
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
	return a != nil && a.Client.valid() && nativetree.Digest(a.ID) && cleanName(a.Destination) && nativecontainer.ApprovalVolume(a.Volume, a.Destination) && nativetree.Digest(a.Identity) && a.VolumeDir.valid() && a.LayerDir.valid()
}

func (p podmanClient) valid() bool {
	return p.FileID != "" && nativecontainer.AbsoluteDir(p.Path) && nativecontainer.AbsoluteDir(p.Home) && nativecontainer.AbsoluteDir(p.Config) && nativecontainer.AbsoluteDir(p.Data) && nativecontainer.AbsoluteDir(p.Run) && nativecontainer.AbsoluteDir(p.Hooks)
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
	if !nativecontainer.AbsoluteDir(path) {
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

func (p podmanClient) inspectJSON(dst any, verb string, argv []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, p.Path, argv...)
	cmd.Env = p.env()
	cmd.Dir = "/"
	cmd.WaitDelay = 200 * time.Millisecond
	var output cappedOutput
	cmd.Stdout = &output
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("local Podman %s inspection unavailable: %w", verb, err)
	}
	if err := json.Unmarshal(output.buf.Bytes(), dst); err != nil {
		return fmt.Errorf("invalid Podman %s inspection: %w", verb, err)
	}
	return nil
}

type containerAction string

const (
	startPrimary  containerAction = "start existing primary process and attach"
	attachPrimary containerAction = "attach to running primary process"
)

type containerReview struct {
	Kind        string          `json:"kind"`
	ID          string          `json:"container_id"`
	Image       string          `json:"image_id"`
	Volume      string          `json:"volume"`
	Destination string          `json:"destination"`
	Cwd         string          `json:"guest_cwd"`
	Argv        []string        `json:"primary_argv"`
	Status      string          `json:"status"`
	Action      containerAction `json:"action"`
}

// All evidence and OS handles belong to one synchronous native transaction.
// The provider does not advance the transaction or select a Podman subcommand.
type containerRun struct {
	store
	out      io.Writer
	operands []string
	podman   string
	lock     *os.File
	tree     tree
	entry    entry
	bindings map[string]binding
	previous *containerApproval
	client   podmanClient
	id       string
	argv     []string
	info     podmanInfo
	found    []podmanContainer
	volumes  []podmanVolume
	c        *podmanContainer
	v        *podmanVolume
	oci      containerOCI
	layer    string
	volumeID string
	rootID   string
	lowerIDs []string
	action   int
	approval containerApproval
	review   containerReview
}

func (x *containerRun) Word(field uint64, literal string) error {
	switch field {
	case 0:
	case 1:
		literal += x.client.Hooks
	case 2:
		literal += x.id
	case 3:
		literal += x.c.Mounts[0].Name
	default:
		return errors.New("unknown native Podman argument")
	}
	x.argv = append(x.argv, literal)
	return nil
}

func (x *containerRun) Effect(op nativecontainer.Operation, arg uint64) (uint64, error) {
	var err error
	switch op {
	case nativecontainer.BindFlags:
		f := flags("container bind")
		f.StringVar(&x.podman, "podman", "/usr/bin/podman", "trusted local Podman executable")
		if err = f.Parse(x.operands); err != nil {
			return 0, err
		}
		x.operands = f.Args()
		return uint64(len(x.operands)) + 1, nil
	case nativecontainer.Lock:
		x.lock, err = x.lockDirectory()
	case nativecontainer.LoadMap:
		x.tree, err = x.load()
	case nativecontainer.SelectEntry:
		i := x.tree.index(x.operands[arg])
		if i < 0 || x.tree.Entries[i].Kind != "container" {
			return 2, nil
		}
		x.entry = x.tree.Entries[i]
	case nativecontainer.LoadBindings:
		x.bindings, err = x.store.bindings()
		if err == nil {
			x.previous = x.bindings[x.entry.ID].Container
		}
	case nativecontainer.CreateClient:
		x.client, err = x.newPodmanClient(x.podman)
		x.id = x.operands[1]
	case nativecontainer.UseApproval:
		if !x.previous.valid() {
			return 2, nil
		}
		x.client, x.id = x.previous.Client, x.previous.ID
	case nativecontainer.CheckPinnedDir:
		if arg == 0 {
			err = x.previous.VolumeDir.check()
		} else {
			err = x.previous.LayerDir.check()
		}
	case nativecontainer.CheckID:
		if !nativetree.Digest(x.id) {
			return 2, nil
		}
	case nativecontainer.CheckExecutable:
		var id string
		id, err = podmanFileID(x.client.Path)
		if err == nil && id != x.client.FileID {
			return 2, nil
		}
	case nativecontainer.CheckHooks:
		err = x.client.checkHooks()
	case nativecontainer.Podman:
		argv := x.argv
		x.argv = x.argv[:0]
		switch arg {
		case nativecontainer.Info:
			err = x.client.inspectJSON(&x.info, "info", argv)
		case nativecontainer.ContainerInspect:
			err = x.client.inspectJSON(&x.found, "container", argv)
			return uint64(len(x.found)) + 1, err
		case nativecontainer.VolumeInspect:
			err = x.client.inspectJSON(&x.volumes, "volume", argv)
			if len(x.volumes) > 0 {
				x.v = &x.volumes[0]
			}
			return uint64(len(x.volumes)) + 1, err
		case nativecontainer.Start, nativecontainer.Attach:
			fmt.Fprintf(os.Stderr, "ROOTLESS CONTAINER (shared host kernel): %s %s, volume %q at %q\n", x.review.Action, x.id, x.review.Volume, x.review.Destination)
			if err = os.Chdir("/"); err == nil {
				err = syscall.Exec(x.client.Path, append([]string{x.client.Path}, argv...), x.client.env())
			}
		default:
			return 0, errors.New("unknown native Podman request")
		}
	case nativecontainer.CheckEngine:
		err = x.info.check()
	case nativecontainer.CheckContainer:
		x.c = &x.found[0]
		x.action, err = x.c.check(x.id)
		return uint64(x.action), err
	case nativecontainer.SaveApproval:
		x.bindings[x.entry.ID] = binding{Container: &x.approval}
		err = x.saveBindings(x.bindings)
	case nativecontainer.CompareApproval:
		if x.approval != *x.previous {
			return 2, nil
		}
	case nativecontainer.PrintReview:
		err = json.NewEncoder(x.out).Encode(x.review)
	default:
		err = x.storageEffect(op)
	}
	return 1, err
}

func containerResult(code int, err error) error {
	if err != nil {
		return err
	}
	return containerEvidenceError(code,
		"usage: container bind [--podman /absolute/podman] ENTRY FULL_ID | container inspect ENTRY | container open --reviewed ENTRY",
		"expected a container entry ID",
		"container has no machine-local approval",
		"rootless Podman requires a non-root operator",
		"expected the full 64-character lowercase container ID (not a name or image)",
		"Podman executable changed; review and rebind",
		"container configuration or persistent storage changed; review and rebind",
		"not a container entry",
		"Podman did not report the exact container ID",
		"persistent volume missing or ambiguous")
}

func launchContainer(e entry, a *containerApproval) error {
	x := containerRun{previous: a}
	return containerResult(nativecontainer.Open(&x, e.Kind, os.Geteuid()))
}

func (s store) containerCommand(args []string, out io.Writer) error {
	x := containerRun{store: s, out: out}
	if len(args) > 0 {
		x.operands = args[1:]
	}
	defer func() {
		if x.lock != nil {
			x.lock.Close()
		}
	}()
	return containerResult(nativecontainer.Command(&x, args, os.Geteuid()))
}
