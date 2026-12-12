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
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

var volumeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)

func below(p, dir string) bool { return strings.HasPrefix(p, dir+"/") }
func guestVolumePath(p string) bool {
	if !absoluteDirName(p) || !cleanName(p) || strings.Contains(p, ":") {
		return false
	}
	for _, reserved := range []string{"/dev", "/proc", "/sys", "/run", "/etc", "/var/run", "/tmp", "/var/tmp"} {
		if p == reserved || below(p, reserved) || below(reserved, p) {
			return false
		}
	}
	return true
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

func explicitFalse(p *bool) bool { return p != nil && !*p }
func (i podmanInfo) check() error {
	if !explicitFalse(i.Host.ServiceIsRemote) || !i.Host.Security.Rootless || !i.Host.Security.SeccompEnabled {
		return errors.New("a verified local, rootless, seccomp-enabled Podman engine is required")
	}
	if !explicitFalse(i.Store.TransientStore) || !absoluteDirName(i.Store.GraphRoot) || !absoluteDirName(i.Store.RunRoot) || i.Store.VolumePath != filepath.Join(i.Store.GraphRoot, "volumes") {
		return errors.New("unverified persistent Podman storage roots")
	}
	return nil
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

func (c *podmanContainer) check() error {
	s, h := c.State, &c.HostConfig
	if !digestPattern.MatchString(c.Image) || c.Pod == nil || *c.Pod != "" || c.Rootfs == nil || *c.Rootfs != "" || !c.Config.Tty || !c.Config.OpenStdin || c.IsInfra || c.IsService || len(c.Dependencies) != 0 {
		return errors.New("expected a standalone interactive image-backed container")
	}
	if s.Running == nil || !explicitFalse(s.Paused) || !explicitFalse(s.Restarting) || !explicitFalse(s.Dead) || s.Checkpointed || !(s.Status == "running" && *s.Running || (s.Status == "exited" || s.Status == "stopped") && !*s.Running) {
		return errors.New("container is neither running nor previously started and stopped")
	}
	if !explicitFalse(h.Privileged) || !explicitFalse(h.AutoRemove) || !h.ReadonlyRootfs || len(h.SecurityOpt) != 1 || h.SecurityOpt[0] != "no-new-privileges" || len(h.Devices)+len(h.CapAdd)+len(h.GroupAdd)+len(h.VolumesFrom)+len(h.Tmpfs)+len(h.PortBindings)+len(c.Config.Secrets) != 0 || c.Config.SdNotifySocket != "" {
		return errors.New("privileged, transient or unverifiable container security configuration")
	}
	if h.NetworkMode != "none" || h.PidMode != "private" || h.UTSMode != "private" || h.CgroupMode != "private" || (h.IpcMode != "private" && h.IpcMode != "shareable") || h.UsernsMode == nil || (*h.UsernsMode != "" && *h.UsernsMode != "private") {
		return errors.New("container must have private namespaces and network none")
	}
	if len(c.Mounts) != 1 || len(h.Binds) != 1 {
		return errors.New("expected exactly one persistent named volume, no host binds")
	}
	m := c.Mounts[0]
	bind := m.Name + ":" + m.Destination
	if m.Type != "volume" || m.Driver != "local" || !m.RW || m.SubPath != "" || (m.Propagation != "" && m.Propagation != "rprivate" && m.Propagation != "private") || !volumeName.MatchString(m.Name) || !guestVolumePath(m.Destination) || !(h.Binds[0] == bind || strings.HasPrefix(h.Binds[0], bind+":")) {
		return errors.New("unverified volume mount or extra host access")
	}
	return nil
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
	p := o.Process
	if !o.Root.Readonly || !p.Terminal || !p.NoNewPrivileges || p.Capabilities == nil || len(p.Args) == 0 || p.Args[0] == "" || !filepath.IsAbs(p.Cwd) || len(o.Linux.Devices) != 0 || !slices.Contains([]string{"SCMP_ACT_ERRNO", "SCMP_ACT_KILL", "SCMP_ACT_KILL_PROCESS", "SCMP_ACT_KILL_THREAD"}, o.Linux.Seccomp.DefaultAction) {
		return errors.New("unverified OCI process isolation or seccomp profile")
	}
	if c.Path != p.Args[0] || !slices.Equal(c.Args, p.Args[1:]) || c.Config.WorkingDir != p.Cwd {
		return errors.New("configured primary process differs from the effective OCI process")
	}
	for _, caps := range p.Capabilities {
		if len(caps) != 0 {
			return errors.New("container capabilities must all be dropped")
		}
	}
	for _, hooks := range o.Hooks {
		if len(hooks) != 0 {
			return errors.New("OCI hooks are not supported")
		}
	}
	ns := map[string]bool{}
	for _, n := range o.Linux.Namespaces {
		if n.Path != "" || ns[n.Type] {
			return errors.New("external or duplicate OCI namespace")
		}
		ns[n.Type] = true
	}
	for _, n := range []string{"pid", "mount", "uts", "ipc", "cgroup", "network"} {
		if !ns[n] {
			return fmt.Errorf("missing private OCI %s namespace", n)
		}
	}
	m := c.Mounts[0]
	seen := map[string]bool{}
	for _, v := range o.Mounts {
		if seen[v.Destination] || !allowedOCIMount(v, m, c.StaticDir, runDir) {
			return fmt.Errorf("unrecognized OCI mount at %q", v.Destination)
		}
		if v.Type == "bind" && v.Destination != m.Destination {
			// The generated /etc/hosts name alone doesn't prove its inode is a
			// regular file (a read-only bind of a socket still permits connect).
			path, err := filepath.EvalSymlinks(v.Source)
			if err != nil || path != v.Source {
				return fmt.Errorf("unverifiable generated OCI mount at %q", v.Destination)
			}
			fi, err := os.Stat(path)
			if err != nil || !(v.Destination == "/dev/shm" && fi.IsDir() || v.Destination != "/dev/shm" && fi.Mode().IsRegular()) {
				return fmt.Errorf("unexpected generated OCI mount at %q", v.Destination)
			}
		}
		for earlier := range seen {
			if below(earlier, v.Destination) {
				return errors.New("OCI mount shadows a previous mount")
			}
		}
		seen[v.Destination] = true
	}
	if !seen[m.Destination] {
		return errors.New("persistent volume missing from OCI specification")
	}
	return nil
}
func allowedOCIMount(v ociMount, m podmanMount, static, run string) bool {
	for _, opt := range v.Options {
		if slices.Contains([]string{"shared", "rshared", "slave", "rslave"}, opt) {
			return false
		}
	}
	switch v.Destination {
	case m.Destination:
		return v.Type == "bind" && v.Source == m.Source && !slices.Contains(v.Options, "ro")
	case "/etc/hosts", "/etc/hostname", "/etc/resolv.conf", "/run/.containerenv":
		return v.Type == "bind" && v.Source == filepath.Join(run, filepath.Base(v.Destination)) && slices.Contains(v.Options, "ro")
	case "/dev/shm":
		return v.Type == "bind" && v.Source == filepath.Join(static, "shm") || v.Type == "tmpfs" && v.Source == "shm"
	case "/tmp", "/var/tmp", "/run", "/dev":
		return v.Type == "tmpfs" && v.Source == "tmpfs"
	case "/proc":
		return v.Type == "proc" && v.Source == "proc"
	case "/dev/pts":
		return v.Type == "devpts" && v.Source == "devpts" && slices.Contains(v.Options, "newinstance")
	case "/dev/mqueue":
		return v.Type == "mqueue" && v.Source == "mqueue"
	case "/sys":
		return v.Type == "sysfs" && v.Source == "sysfs" && slices.Contains(v.Options, "ro")
	case "/sys/fs/cgroup":
		return v.Type == "cgroup" && v.Source == "cgroup" && slices.Contains(v.Options, "ro")
	default:
		return false
	}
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
		if mount == volumeRoot || mount == filepath.Dir(path) || mount == path || below(mount, path) {
			return errors.New("named volume contains an external filesystem mount")
		}
	}
	return s.Err()
}

func verifyContainer(p podmanClient, info podmanInfo, c *podmanContainer, v podmanVolume) (containerApproval, containerReview, error) {
	var a containerApproval
	var r containerReview
	m := c.Mounts[0]
	st := info.Store
	var options map[string]string
	if v.Name != m.Name || v.Driver != "local" || v.Scope != "local" || v.Anonymous || v.NeedsCopyUp || v.StorageID != "" || v.CreatedAt.IsZero() || json.Unmarshal(v.Options, &options) != nil || len(options) != 0 || v.Mountpoint != filepath.Join(st.VolumePath, m.Name, "_data") || m.Source != v.Mountpoint {
		return a, r, errors.New("expected existing initialized local named volume with no mount options")
	}
	volID, err := canonicalDirID(v.Mountpoint)
	if err != nil {
		return a, r, fmt.Errorf("persistent volume storage: %w", err)
	}
	if err := checkVolumeMounts(v.Mountpoint, st.VolumePath); err != nil {
		return a, r, err
	}
	if (c.Driver != "vfs" && c.Driver != "overlay") || c.GraphDriver.Name != c.Driver {
		return a, r, errors.New("unverified container storage driver")
	}
	suffix := filepath.Join(c.Driver+"-containers", c.ID, "userdata")
	if c.StaticDir != filepath.Join(st.GraphRoot, suffix) || c.OCIConfigPath != filepath.Join(c.StaticDir, "config.json") {
		return a, r, errors.New("missing or unexpected effective OCI configuration location")
	}
	if _, err := canonicalDirID(c.StaticDir); err != nil {
		return a, r, err
	}
	o, err := readContainerOCI(c.OCIConfigPath)
	if err != nil {
		return a, r, err
	}
	if err := o.check(c, filepath.Join(st.RunRoot, suffix)); err != nil {
		return a, r, err
	}
	layer := o.Root.Path
	var lowerIDs []string
	if c.Driver == "overlay" {
		layer = c.GraphDriver.Data["UpperDir"]
		if filepath.Base(layer) != "diff" || !digestPattern.MatchString(filepath.Base(filepath.Dir(layer))) || o.Root.Path != filepath.Join(filepath.Dir(layer), "merged") {
			return a, r, errors.New("unverified container overlay layer")
		}
		for _, lower := range strings.Split(c.GraphDriver.Data["LowerDir"], ":") {
			resolved, err := filepath.EvalSymlinks(lower)
			if err != nil || !below(resolved, filepath.Join(st.GraphRoot, "overlay")) {
				return a, r, errors.New("missing or unverifiable underlying image layer")
			}
			id, err := canonicalDirID(resolved)
			if err != nil {
				return a, r, err
			}
			lowerIDs = append(lowerIDs, id)
		}
	} else if filepath.Dir(layer) != filepath.Join(st.GraphRoot, "vfs", "dir") || !digestPattern.MatchString(filepath.Base(layer)) {
		return a, r, errors.New("unexpected vfs container layer")
	}
	if !absoluteDirName(layer) || !below(layer, filepath.Join(st.GraphRoot, c.Driver)) {
		return a, r, errors.New("unverified container root filesystem")
	}
	rootID, err := canonicalDirID(layer)
	if err != nil {
		return a, r, fmt.Errorf("container layer missing: %w", err)
	}
	// Podman may emit unrelated sibling mounts in a different order on restart.
	// Parent-after-child and duplicate destinations were already refused.
	slices.SortFunc(o.Mounts, func(x, y ociMount) int { return strings.Compare(x.Destination, y.Destination) })
	h := sha256.New()
	if err := json.NewEncoder(h).Encode([]any{c.Image, v.CreatedAt, lowerIDs, o.Process, o.Linux.Seccomp, o.Mounts}); err != nil {
		return a, r, err
	}
	a = containerApproval{Client: p, ID: c.ID, Volume: v.Name, Destination: m.Destination, Identity: hex.EncodeToString(h.Sum(nil)), VolumeDir: podmanDirectory{v.Mountpoint, volID}, LayerDir: podmanDirectory{layer, rootID}}
	action := "start existing primary process and attach"
	if c.State.Status == "running" {
		action = "attach to running primary process"
	}
	r = containerReview{Kind: "rootless-container", ID: c.ID, Image: c.Image, Volume: v.Name, Destination: m.Destination, Cwd: o.Process.Cwd, Argv: o.Process.Args, Status: c.State.Status, Action: action}
	return a, r, nil
}
