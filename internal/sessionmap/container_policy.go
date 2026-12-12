package sessionmap

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/shahzadlone/session-map/internal/nativecontainer"
)

func containerEvidenceError(code int, messages ...string) error {
	if code == 0 {
		return nil
	}
	if code > 0 && code <= len(messages) {
		return errors.New(messages[code-1])
	}
	return errors.New("invalid container inspection evidence")
}

type podmanInfo struct {
	Host struct {
		Security        struct{ Rootless, SeccompEnabled bool }
		ServiceIsRemote *bool
	}
	Store struct {
		GraphRoot, RunRoot, VolumePath string
		TransientStore                 *bool
	}
}

func (i podmanInfo) check() error {
	var r nativecontainer.Record
	r.OptionalFlags(i.Host.ServiceIsRemote)
	r.Flags(i.Host.Security.Rootless, i.Host.Security.SeccompEnabled)
	r.OptionalFlags(i.Store.TransientStore)
	r.Text(i.Store.GraphRoot, i.Store.RunRoot, i.Store.VolumePath)
	return containerEvidenceError(nativecontainer.Engine(r),
		"a verified local, rootless, seccomp-enabled Podman engine is required",
		"unverified persistent Podman storage roots")
}

type podmanMount struct {
	Type, Driver, Name, Source, Destination, Propagation, SubPath string
	RW                                                            bool
}
type podmanContainer struct {
	ID, Image, StaticDir, OCIConfigPath, Driver string
	Path                                        string
	Args, Dependencies                          []string
	IsInfra, IsService                          bool
	Pod, Rootfs                                 *string
	GraphDriver                                 struct {
		Name string
		Data map[string]string
	}
	Mounts []podmanMount
	State  struct {
		Status                   string
		Running                  *bool
		Paused, Restarting, Dead *bool
		Checkpointed             bool
	}
	Config struct {
		Tty, OpenStdin bool
		Secrets        []json.RawMessage
		SdNotifySocket string
		WorkingDir     string
	}
	HostConfig struct {
		Privileged, AutoRemove                             *bool
		ReadonlyRootfs                                     bool
		NetworkMode, PidMode, IpcMode, UTSMode, CgroupMode string
		UsernsMode                                         *string
		Binds, SecurityOpt                                 []string
		Devices, CapAdd, GroupAdd, VolumesFrom             []json.RawMessage
		Tmpfs, PortBindings                                map[string]json.RawMessage
	}
}

func (c *podmanContainer) check(expectedID string) (int, error) {
	s, h := &c.State, &c.HostConfig
	var r nativecontainer.Record
	r.Text(expectedID, c.ID, c.Image)
	r.OptionalText(c.Pod)
	r.OptionalText(c.Rootfs)
	r.Flags(c.Config.Tty, c.Config.OpenStdin, c.IsInfra, c.IsService)
	r.Count(len(c.Dependencies))
	r.Text(s.Status)
	r.OptionalFlags(s.Running, s.Paused, s.Restarting, s.Dead)
	r.Flags(s.Checkpointed)
	r.OptionalFlags(h.Privileged, h.AutoRemove)
	r.Flags(h.ReadonlyRootfs)
	r.Count(len(h.SecurityOpt))
	if len(h.SecurityOpt) > 0 {
		r.Text(h.SecurityOpt[0])
	}
	r.Count(len(h.Devices) + len(h.CapAdd) + len(h.GroupAdd) + len(h.VolumesFrom) + len(h.Tmpfs) + len(h.PortBindings) + len(c.Config.Secrets))
	r.Text(c.Config.SdNotifySocket, h.NetworkMode, h.PidMode, h.UTSMode, h.CgroupMode, h.IpcMode)
	r.OptionalText(h.UsernsMode)
	r.Count(len(c.Mounts))
	r.Count(len(h.Binds))
	if len(c.Mounts) > 0 {
		m := &c.Mounts[0]
		r.Text(m.Type, m.Driver)
		r.Flags(m.RW)
		r.Text(m.SubPath, m.Propagation, m.Name, m.Destination)
		r.Flags(cleanName(m.Destination))
	}
	if len(h.Binds) > 0 {
		r.Text(h.Binds[0])
	}
	reason, action := nativecontainer.Inspect(r)
	if err := containerEvidenceError(reason,
		"expected a standalone interactive image-backed container",
		"container is neither running nor previously started and stopped",
		"privileged, transient or unverifiable container security configuration",
		"container must have private namespaces and network none",
		"expected exactly one persistent named volume, no host binds",
		"unverified volume mount or extra host access",
		"Podman did not report the exact container ID"); err != nil {
		return 0, err
	}
	return action, nil
}

type podmanVolume struct {
	Name, Driver, Mountpoint, Scope, StorageID string
	CreatedAt                                  time.Time
	Anonymous, NeedsCopyUp                     bool
	Options                                    json.RawMessage
}

type ociMount struct {
	Type, Source, Destination string
	Options                   []string
}
type containerOCI struct {
	Root struct {
		Path     string
		Readonly bool
	}
	Process struct {
		Args, Env                 []string
		Cwd                       string
		Terminal, NoNewPrivileges bool
		User                      json.RawMessage
		Capabilities              map[string][]string
	}
	Hooks  map[string][]json.RawMessage
	Mounts []ociMount
	Linux  struct {
		Namespaces []struct{ Type, Path string }
		Devices    []json.RawMessage
		Seccomp    struct {
			DefaultAction string
			Architectures []string
			Syscalls      []json.RawMessage
		}
	}
}

// Inspect.Mounts excludes runtime-injected mounts. Check the actual local OCI
// spec as well; e.g. a host socket from mounts.conf must not pass as a volume.
func (o *containerOCI) check(c *podmanContainer, runDir string) error {
	p := &o.Process
	var r nativecontainer.Record
	r.Flags(o.Root.Readonly, p.Terminal, p.NoNewPrivileges, p.Capabilities != nil)
	r.Count(len(o.Linux.Devices))
	r.Text(o.Linux.Seccomp.DefaultAction, p.Cwd)
	r.Vector(p.Args)
	r.Text(c.Path)
	r.Vector(c.Args)
	r.Text(c.Config.WorkingDir)
	var caps, hooks int
	for _, group := range p.Capabilities {
		caps += len(group)
	}
	for _, group := range o.Hooks {
		hooks += len(group)
	}
	r.Count(caps)
	r.Count(hooks)
	if err := containerEvidenceError(nativecontainer.Process(r),
		"unverified OCI process isolation or seccomp profile",
		"configured primary process differs from the effective OCI process",
		"container capabilities must all be dropped",
		"OCI hooks are not supported"); err != nil {
		return err
	}

	ns := o.Linux.Namespaces
	slices.SortFunc(ns, func(x, y struct{ Type, Path string }) int { return strings.Compare(x.Type, y.Type) })
	r = r[:0]
	for _, n := range ns {
		r.Text(n.Type, n.Path)
	}
	if err := containerEvidenceError(nativecontainer.Namespaces(r),
		"external or duplicate OCI namespace",
		"missing private OCI pid namespace",
		"missing private OCI mount namespace",
		"missing private OCI uts namespace",
		"missing private OCI ipc namespace",
		"missing private OCI cgroup namespace",
		"missing private OCI network namespace"); err != nil {
		return err
	}

	m := c.Mounts[0]
	r = r[:0]
	r.Text(m.Destination, m.Source, c.StaticDir, runDir)
	for _, v := range o.Mounts {
		r.Text(v.Destination)
	}
	for _, v := range o.Mounts {
		r.Text(v.Type, v.Source)
		r.Count(len(v.Options))
		r.Text(v.Options...)
	}
	actions := make([]byte, len(o.Mounts))
	reason := nativecontainer.Mounts(r, actions)
	if reason < 0 {
		return errors.New("invalid OCI mount evidence")
	}
	for i, v := range o.Mounts {
		if reason != 0 && i == reason/4 {
			if reason%4 == 2 {
				return errors.New("OCI mount shadows a previous mount")
			}
			return fmt.Errorf("unrecognized OCI mount at %q", v.Destination)
		}
		if actions[i] == 0 {
			continue
		}
		// A read-only bind of a socket still permits connect. Verify the
		// generated file/directory named by the native mount rule.
		path, err := filepath.EvalSymlinks(v.Source)
		if err != nil || path != v.Source {
			return fmt.Errorf("unverifiable generated OCI mount at %q", v.Destination)
		}
		fi, err := os.Stat(path)
		if err != nil || !(actions[i] == 1 && fi.Mode().IsRegular() || actions[i] == 2 && fi.IsDir()) {
			return fmt.Errorf("unexpected generated OCI mount at %q", v.Destination)
		}
	}
	if reason != 0 {
		return errors.New("persistent volume missing from OCI specification")
	}
	return nil
}

func canonicalDirID(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	if resolved != path {
		return "", errors.New("storage symlinks are not supported")
	}
	fi, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", errors.New("expected existing storage directory")
	}
	st := fi.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%d:%d", st.Dev, st.Ino), nil
}

func readContainerOCI(path string) (containerOCI, error) {
	var o containerOCI
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return o, fmt.Errorf("effective OCI configuration unavailable: %w", err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return o, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > maxBytes || fi.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) || fi.Mode().Perm()&0022 != 0 {
		return o, errors.New("untrusted effective OCI configuration")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return o, err
	}
	if len(data) > maxBytes {
		return o, errors.New("OCI configuration too large")
	}
	err = json.Unmarshal(data, &o)
	return o, err
}

func checkVolumeMounts(path, volumeRoot string) error {
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return err
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	esc := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	for s.Scan() {
		fields := strings.Fields(s.Text())
		if len(fields) < 6 {
			return errors.New("malformed host mount inventory")
		}
		mount := esc.Replace(fields[4])
		if nativecontainer.ExternalMount(mount, path, volumeRoot) {
			return errors.New("named volume contains an external filesystem mount")
		}
	}
	return s.Err()
}

func (x *containerRun) storageEffect(op nativecontainer.Operation) error {
	c, v := x.c, x.v
	m, st := &c.Mounts[0], &x.info.Store
	var evidence nativecontainer.Record
	switch op {
	case nativecontainer.CheckVolume:
		var options map[string]string
		evidence.Text(v.Name, m.Name, v.Driver, v.Scope, v.StorageID)
		evidence.Flags(v.Anonymous, v.NeedsCopyUp, !v.CreatedAt.IsZero(), json.Unmarshal(v.Options, &options) == nil)
		evidence.Count(len(options))
		evidence.Text(v.Mountpoint, m.Source, st.VolumePath)
		if !nativecontainer.Volume(evidence) {
			return errors.New("expected existing initialized local named volume with no mount options")
		}
	case nativecontainer.PinVolume:
		id, err := canonicalDirID(v.Mountpoint)
		if err != nil {
			return fmt.Errorf("persistent volume storage: %w", err)
		}
		x.volumeID = id
	case nativecontainer.ReadMountInventory:
		return checkVolumeMounts(v.Mountpoint, st.VolumePath)
	case nativecontainer.CheckStorage:
		evidence.Text(c.Driver, c.GraphDriver.Name, st.GraphRoot, c.ID, c.StaticDir, c.OCIConfigPath)
		return containerEvidenceError(nativecontainer.Storage(evidence), "unverified container storage driver", "missing or unexpected effective OCI configuration location")
	case nativecontainer.CheckStaticDir:
		_, err := canonicalDirID(c.StaticDir)
		return err
	case nativecontainer.ReadOCI:
		var err error
		x.oci, err = readContainerOCI(c.OCIConfigPath)
		return err
	case nativecontainer.CheckOCI:
		runDir := filepath.Join(st.RunRoot, c.Driver+"-containers", c.ID, "userdata")
		return x.oci.check(c, runDir)
	case nativecontainer.CheckLayer:
		x.layer = x.oci.Root.Path
		if c.Driver == "overlay" {
			x.layer = c.GraphDriver.Data["UpperDir"]
		}
		evidence.Text(c.Driver, st.GraphRoot, x.layer, x.oci.Root.Path)
		return containerEvidenceError(nativecontainer.Layer(evidence), "unverified container overlay layer", "unexpected vfs container layer", "unverified container root filesystem")
	case nativecontainer.PinLayers:
		if c.Driver == "overlay" {
			for lower := range strings.SplitSeq(c.GraphDriver.Data["LowerDir"], ":") {
				resolved, err := filepath.EvalSymlinks(lower)
				if err != nil || !nativecontainer.Lower(resolved, st.GraphRoot) {
					return errors.New("missing or unverifiable underlying image layer")
				}
				id, err := canonicalDirID(resolved)
				if err != nil {
					return err
				}
				x.lowerIDs = append(x.lowerIDs, id)
			}
		}
		id, err := canonicalDirID(x.layer)
		if err != nil {
			return fmt.Errorf("container layer missing: %w", err)
		}
		x.rootID = id
	case nativecontainer.MakeReview:
		// Canonicalize siblings only after checking the original mount order.
		o := &x.oci
		slices.SortFunc(o.Mounts, func(a, b ociMount) int { return strings.Compare(a.Destination, b.Destination) })
		h := sha256.New()
		if err := json.NewEncoder(h).Encode([]any{c.Image, v.CreatedAt, x.lowerIDs, o.Process, o.Linux.Seccomp, o.Mounts}); err != nil {
			return err
		}
		x.approval = containerApproval{Client: x.client, ID: c.ID, Volume: v.Name, Destination: m.Destination, Identity: hex.EncodeToString(h.Sum(nil)), VolumeDir: podmanDirectory{v.Mountpoint, x.volumeID}, LayerDir: podmanDirectory{x.layer, x.rootID}}
		action := [...]containerAction{1: startPrimary, 2: attachPrimary}[x.action]
		x.review = containerReview{Kind: "rootless-container", ID: c.ID, Image: c.Image, Volume: v.Name, Destination: m.Destination, Cwd: o.Process.Cwd, Argv: o.Process.Args, Status: c.State.Status, Action: action}
	default:
		return errors.New("unknown native container storage operation")
	}
	return nil
}
