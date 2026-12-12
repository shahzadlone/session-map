package sessionmap

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type podmanFixture struct {
	dir  string
	info podmanInfo
	c    podmanContainer
	vol  podmanVolume
	oci  containerOCI
}

func fixtureDecode(t *testing.T, text string, v any) {
	t.Helper()
	if err := json.Unmarshal([]byte(text), v); err != nil {
		t.Fatal(err)
	}
}
func fixtureJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
}
func newPodmanFixture(t *testing.T) *podmanFixture {
	t.Helper()
	f := &podmanFixture{dir: t.TempDir()}
	fixtureDecode(t, `{"Host":{"ServiceIsRemote":false,"Security":{"Rootless":true,"SeccompEnabled":true}},"Store":{"TransientStore":false}}`, &f.info)
	f.info.Store.GraphRoot = f.dir
	f.info.Store.VolumePath = filepath.Join(f.dir, "volumes")
	f.info.Store.RunRoot = filepath.Join(f.dir, "run")
	fixtureDecode(t, `{"Rootfs":"","Pod":"","Driver":"vfs","GraphDriver":{"Name":"vfs"},"State":{"Status":"exited","Running":false,"Paused":false,"Restarting":false,"Dead":false},"Config":{"Tty":true,"OpenStdin":true},"HostConfig":{"SecurityOpt":["no-new-privileges"],"ReadonlyRootfs":true,"Privileged":false,"AutoRemove":false,"UsernsMode":"","NetworkMode":"none","PidMode":"private","UTSMode":"private","CgroupMode":"private","IpcMode":"shareable","Binds":["work:/work:rprivate,rbind"]},"Mounts":[{"Name":"work","Type":"volume","Driver":"local","Destination":"/work","RW":true}]}`, &f.c)
	f.c.ID = strings.Repeat("a", 64)
	f.c.Path = "/usr/bin/worker"
	f.c.Args = []string{"one argument"}
	f.c.Config.WorkingDir = "/work"
	f.c.Image = strings.Repeat("b", 64)
	f.c.StaticDir = filepath.Join(f.dir, "vfs-containers", f.c.ID, "userdata")
	f.c.OCIConfigPath = filepath.Join(f.c.StaticDir, "config.json")
	fixtureDecode(t, `{"Name":"work","Driver":"local","Scope":"local","CreatedAt":"2026-01-01T01:02:03Z","Options":{}}`, &f.vol)
	f.vol.Mountpoint = filepath.Join(f.info.Store.VolumePath, "work", "_data")
	f.c.Mounts[0].Source = f.vol.Mountpoint
	fixtureDecode(t, `{"root":{"readonly":true},"process":{"terminal":true,"args":["/usr/bin/worker","one argument"],"cwd":"/work","capabilities":{},"noNewPrivileges":true},"linux":{"namespaces":[{"type":"pid"},{"type":"ipc"},{"type":"network"},{"type":"mount"},{"type":"uts"},{"type":"cgroup"}],"seccomp":{"defaultAction":"SCMP_ACT_ERRNO"}},"mounts":[{"type":"bind","destination":"/work","options":["rprivate","rbind"]},{"type":"proc","source":"proc","destination":"/proc"}]}`, &f.oci)
	f.oci.Root.Path = filepath.Join(f.dir, "vfs", "dir", strings.Repeat("c", 64))
	f.oci.Mounts[0].Source = f.vol.Mountpoint
	for _, path := range []string{f.oci.Root.Path, f.c.StaticDir, f.vol.Mountpoint} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	return f
}
func (f *podmanFixture) observe(t *testing.T) (containerApproval, containerReview, error) {
	t.Helper()
	fixtureJSON(t, f.c.OCIConfigPath, f.oci)
	if err := f.info.check(); err != nil {
		return containerApproval{}, containerReview{}, err
	}
	if err := f.c.check(); err != nil {
		return containerApproval{}, containerReview{}, err
	}
	return verifyContainer(podmanClient{}, f.info, &f.c, f.vol)
}

func TestContainerRefusesUnverifiedEvidence(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*podmanFixture)
	}{
		{"remote", func(f *podmanFixture) { *f.info.Host.ServiceIsRemote = true }},
		{"missing local engine evidence", func(f *podmanFixture) { f.info.Host.ServiceIsRemote = nil }},
		{"rootful", func(f *podmanFixture) { f.info.Host.Security.Rootless = false }},
		{"transient storage", func(f *podmanFixture) { *f.info.Store.TransientStore = true }},
		{"paused", func(f *podmanFixture) { *f.c.State.Paused = true }},
		{"missing privilege field", func(f *podmanFixture) { f.c.HostConfig.Privileged = nil }},
		{"privileged", func(f *podmanFixture) { *f.c.HostConfig.Privileged = true }},
		{"shared pid namespace", func(f *podmanFixture) { f.c.HostConfig.PidMode = "host" }},
		{"auto remove", func(f *podmanFixture) { *f.c.HostConfig.AutoRemove = true }},
		{"unconfined", func(f *podmanFixture) {
			f.c.HostConfig.SecurityOpt = append(f.c.HostConfig.SecurityOpt, "seccomp=unconfined")
		}},
		{"home bind", func(f *podmanFixture) { f.c.Mounts[0].Type = "bind"; f.c.Mounts[0].Source = "/home/operator" }},
		{"hidden socket bind", func(f *podmanFixture) {
			f.oci.Mounts = append(f.oci.Mounts, ociMount{Type: "bind", Destination: "/socket", Source: "/run/docker.sock"})
		}},
		{"named volume actually bind-mounts host", func(f *podmanFixture) { f.vol.Options = json.RawMessage(`{"device":"/","o":"bind"}`) }},
		{"volume mount properties absent", func(f *podmanFixture) { f.vol.Options = nil }},
		{"anonymous volume", func(f *podmanFixture) { f.vol.Anonymous = true }},
		{"uninitialized volume", func(f *podmanFixture) { f.vol.NeedsCopyUp = true }},
		{"unverified capabilities", func(f *podmanFixture) { f.oci.Process.Capabilities = nil }},
		{"extra capability", func(f *podmanFixture) { f.oci.Process.Capabilities["bounding"] = []string{"CAP_SYS_ADMIN"} }},
		{"unconstrained seccomp", func(f *podmanFixture) { f.oci.Linux.Seccomp.DefaultAction = "SCMP_ACT_ALLOW" }},
		{"external namespace", func(f *podmanFixture) { f.oci.Linux.Namespaces[0].Path = "/proc/1/ns/pid" }},
		{"OCI ignored volume", func(f *podmanFixture) { f.oci.Mounts = f.oci.Mounts[1:] }},
		{"OCI hook", func(f *podmanFixture) {
			f.oci.Hooks = map[string][]json.RawMessage{"prestart": {json.RawMessage(`{"path":"/bin/sh"}`)}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPodmanFixture(t)
			tc.change(f)
			if _, _, err := f.observe(t); err == nil {
				t.Fatal("unsafe or unverified target accepted")
			}
		})
	}
}

func TestContainerPinsStorageNotRuntimePhase(t *testing.T) {
	f := newPodmanFixture(t)
	a, r, err := f.observe(t)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.launchArgs(), []string{"container", "start", "--attach", "--interactive", f.c.ID}) {
		t.Fatal(r.launchArgs())
	}
	f.c.State.Status = "running"
	*f.c.State.Running = true
	slices.Reverse(f.oci.Mounts)
	b, r, err := f.observe(t)
	if err != nil || b != a || !slices.Equal(r.launchArgs(), []string{"container", "attach", f.c.ID}) {
		t.Fatal("running attaches to same persistent identity", r, err)
	}
	if err = os.Rename(f.vol.Mountpoint, f.vol.Mountpoint+"-old"); err != nil {
		t.Fatal(err)
	}
	if _, _, err = f.observe(t); err == nil {
		t.Fatal("missing volume accepted")
	}
	if err = os.Symlink(f.vol.Mountpoint+"-old", f.vol.Mountpoint); err != nil {
		t.Fatal(err)
	}
	if _, _, err = f.observe(t); err == nil {
		t.Fatal("redirected volume accepted")
	}
	if err = os.Remove(f.vol.Mountpoint); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(f.vol.Mountpoint, 0700); err != nil {
		t.Fatal(err)
	}
	now, _, err := f.observe(t)
	if err != nil || now == a {
		t.Fatal("replacement storage accepted as the original", err)
	}
	if err = os.Remove(f.oci.Root.Path); err != nil {
		t.Fatal(err)
	}
	if _, _, err = f.observe(t); err == nil {
		t.Fatal("missing container layer accepted")
	}
}

func TestContainerMachineApproval(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("local Podman binding requires a non-root user")
	}
	s := sandbox(t)
	f := newPodmanFixture(t)
	t.Setenv("HOME", f.dir)
	t.Setenv("CONTAINER_HOST", "ssh://do-not-contact.invalid")
	t.Setenv("DOCKER_HOST", "unix:///do-not-contact")
	fixtureJSON(t, f.c.OCIConfigPath, f.oci)
	fixtureJSON(t, filepath.Join(f.dir, "info"), f.info)
	fixtureJSON(t, filepath.Join(f.dir, "container"), []podmanContainer{f.c})
	fixtureJSON(t, filepath.Join(f.dir, "volume"), []podmanVolume{f.vol})
	pod := filepath.Join(f.dir, "podman")
	script := `#!/bin/sh
set -eu
dir=${0%/*}
[ "$1" = --remote=false ] && [ "$2" = --default-mounts-file=/dev/null ] || exit 5
case "$3" in --hooks-dir=/*) ;; *) exit 6;; esac
[ -z "${CONTAINER_HOST-}${DOCKER_HOST-}" ] && [ "$HOME" = "$dir" ] || exit 7
shift 3
case "$1:$2" in info:--format|volume:inspect|container:inspect) cat "$dir/$1";; *) exit 8;; esac
`
	if err := os.WriteFile(pod, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	id := run(t, s, "add", "container", "Notebook")
	run(t, s, "container", "bind", "--podman", pod, id, f.c.ID)
	run(t, s, "rename", id, "Archive")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	if r := run(t, s, "container", "inspect", id); !strings.Contains(r, "start existing primary process") {
		t.Fatal(r)
	}
	data, err := os.ReadFile(s.path)
	if err != nil || strings.Contains(string(data), f.dir) || strings.Contains(string(data), f.c.ID) {
		t.Fatal("container approval leaked into portable map", err)
	}
	deny(t, s, "container", "open", id)
	deny(t, s, "open", id)
	if err = os.Rename(pod, pod+"-old"); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(pod, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	deny(t, s, "container", "inspect", id)
	run(t, s, "retarget", id, "local")
	deny(t, s, "open", id)
	run(t, s, "retarget", id, "container")
	deny(t, s, "container", "inspect", id)
}
