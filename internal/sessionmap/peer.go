package sessionmap

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/shahzadlone/session-map/internal/nativepeer"
	"github.com/shahzadlone/session-map/internal/nativetree"
)

const peerUsage = "peer bind --host HOST --user USER [--port PORT] --host-key /ABS/ssh_host_ed25519_key.pub --identity /ABS/PRIVATE_KEY --project ID --owner OWNER --generation N ENTRY | unbind|status|inspect|refresh|attach ENTRY"

var peerStates = [...]string{"unobserved", "running-observed", "stopped-observed", "blocked", "unavailable", "pin-mismatch"}

type peerTarget struct {
	ProjectID  string `json:"project_id"`
	Owner      string `json:"owner"`
	Generation uint64 `json:"generation"`
}

func (p peerTarget) valid() bool {
	return nativetree.BayID(p.ProjectID) && nativetree.EntryID(p.Owner) && p.Generation > 0
}

type peerObservation struct {
	peerTarget
	Host       string    `json:"host"`
	State      string    `json:"state"`
	ObservedAt time.Time `json:"observed_at,omitzero"`
}
type peerPin struct {
	peerObservation
	Entry    string `json:"entry_id"`
	User     string `json:"user"`
	Port     int    `json:"port"`
	HostKey  string `json:"ed25519_host_key"`
	Identity string `json:"identity_path"`
}

func peerKey(b64 string) bool {
	// SSH wire string "ssh-ed25519", followed by a 32-byte public key.
	const prefix = "\x00\x00\x00\x0bssh-ed25519\x00\x00\x00\x20"
	var raw [len(prefix) + 32]byte
	if len(b64) != base64.StdEncoding.EncodedLen(len(raw)) || strings.ContainsAny(b64, "\r\n") {
		return false
	}
	n, err := base64.StdEncoding.Strict().Decode(raw[:], []byte(b64))
	return err == nil && n == len(raw) && bytes.HasPrefix(raw[:], []byte(prefix))
}
func (p *peerPin) valid() bool {
	addr, err := netip.ParseAddr(p.Host)
	v6 := err == nil && addr.Is6() && addr.Zone() == ""
	if !p.peerTarget.valid() || !validEntryID(p.Entry) || !nativepeer.Endpoint(p.Host, p.User, p.Port, v6) || !peerKey(p.HostKey) || !peerIdentityPath(p.Identity) {
		return false
	}
	for i, state := range peerStates {
		if p.State == state {
			return p.ObservedAt.IsZero() == (i == nativepeer.Unobserved)
		}
	}
	return false
}
func peerIdentityPath(path string) bool {
	// OpenSSH expands tokens in IdentityFile (including % and ${...}).
	return filepath.IsAbs(path) && filepath.Clean(path) == path && !strings.ContainsAny(path, "%$~\x00\r\n")
}
func (s store) peerPinPath(id string) string {
	return strings.TrimSuffix(s.bindingsPath(), ".json") + ".peer." + id + ".json"
}
func (s store) clearPeerPin(id string) error {
	if !validEntryID(id) {
		return errors.New("invalid entry ID")
	}
	err := removePrivate(s.peerPinPath(id))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
func (s store) readPeer(id string) (*peerPin, error) {
	if !validEntryID(id) {
		return nil, errors.New("invalid entry ID")
	}
	var p peerPin
	err := readJSON(s.peerPinPath(id), &p, true)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if p.Entry != id || !p.valid() {
		return nil, errors.New("invalid private peer approval")
	}
	return &p, nil
}

// This accessor never looks up a host, opens an SSH key, or contacts Bay.
func (s store) peerEvidence(e entry) (*peerObservation, error) {
	if e.Kind != "bay" {
		return nil, nil
	}
	p, err := s.readPeer(e.ID)
	if p == nil || err != nil || e.Bay != p.ProjectID {
		return nil, err
	}
	return &p.peerObservation, nil
}
func peerBindArgs(args []string) (*peerPin, error) {
	p := &peerPin{}
	fs := flags("peer bind")
	fs.StringVar(&p.Host, "host", "", "")
	fs.StringVar(&p.User, "user", "", "")
	fs.StringVar(&p.ProjectID, "project", "", "")
	fs.StringVar(&p.Owner, "owner", "", "")
	fs.StringVar(&p.Identity, "identity", "", "")
	port := fs.String("port", "22", "")
	gen := fs.String("generation", "", "")
	pub := fs.String("host-key", "", "")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() != 1 || !filepath.IsAbs(*pub) {
		return nil, errors.New(peerUsage)
	}
	p.Entry = fs.Arg(0)
	p.Port, _ = strconv.Atoi(*port)
	p.Generation, _ = strconv.ParseUint(*gen, 10, 64)
	if strconv.FormatUint(p.Generation, 10) != *gen {
		return nil, errors.New("invalid generation")
	}
	p.State = peerStates[nativepeer.Unobserved]
	b, err := peerReadFile(*pub, 4096, false)
	if err != nil {
		return nil, err
	}
	words := strings.Fields(strings.TrimSpace(string(b)))
	if len(words) < 2 || words[0] != "ssh-ed25519" || bytes.Contains(bytes.TrimRight(b, "\r\n"), []byte("\n")) {
		return nil, errors.New("expected one OpenSSH Ed25519 host public key, obtained independently")
	}
	p.HostKey = words[1]
	if !p.valid() {
		return nil, errors.New("invalid peer endpoint, key, project or owner pin")
	}
	if err := peerIdentity(p.Identity); err != nil {
		return nil, err
	}
	return p, nil
}

type peerWire struct {
	Version int `json:"version"`
	peerTarget
	State int    `json:"state"`
	VM    string `json:"vm,omitempty"`
}

func (w peerWire) checked(t peerTarget) int {
	if w.Version != 1 || w.State < nativepeer.Running || w.State > nativepeer.Mismatch {
		return nativepeer.Unavailable
	}
	if w.peerTarget != t {
		return nativepeer.Mismatch
	}
	if w.State == nativepeer.Running && !peerVM(w.VM) {
		return nativepeer.Unavailable
	}
	return w.State
}
func peerVM(id string) bool {
	if len(id) != 24 || !strings.HasPrefix(id, "bay-") {
		return false
	}
	for _, c := range id[4:] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
func peerTTY(out io.Writer) bool {
	f, ok := out.(*os.File)
	if !ok {
		return false
	}
	if _, _, err := terminalSize(f.Fd()); err != nil {
		return false
	}
	_, _, err := terminalSize(os.Stdin.Fd())
	return err == nil
}
func (s store) peerCommand(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(peerUsage)
	}
	mode := nativepeer.Request(args[0], len(args))
	if mode == nativepeer.Bad {
		return errors.New(peerUsage)
	}
	if mode == nativepeer.Server {
		return peerServe(args[1:], out)
	}
	var p *peerPin
	var err error
	id := args[1]
	if mode == nativepeer.Bind {
		p, err = peerBindArgs(args[1:])
		if err != nil {
			return err
		}
		id = p.Entry
	}
	if !validEntryID(id) {
		return errors.New("invalid entry ID")
	}
	var ssh *peerSSH
	defer func() {
		if ssh != nil {
			ssh.close()
		}
	}()
	var attached *exec.Cmd
	var failure error
	err = s.locked(func() error {
		t, err := s.load()
		if err != nil {
			return err
		}
		i := t.index(id)
		if i < 0 {
			return errors.New("unknown peer entry")
		}
		e := t.Entries[i]
		if mode != nativepeer.Bind {
			p, err = s.readPeer(id)
			if err != nil {
				return err
			}
		}
		matches := p != nil && p.ProjectID == e.Bay
		var live peerWire
		return nativepeer.Client(mode, e.Kind, matches, func(op int) (int, error) {
			switch op {
			case nativepeer.Install, nativepeer.Cache:
				return 1, savePrivate(s.peerPinPath(id), p)
			case nativepeer.Remove:
				return 1, s.clearPeerPin(id)
			case nativepeer.Report:
				return 1, json.NewEncoder(out).Encode(&p.peerObservation)
			case nativepeer.Terminal:
				if !peerTTY(out) {
					return 0, errors.New("peer attach requires a terminal on stdin and stdout")
				}
				return 1, nil
			case nativepeer.Observe:
				state := nativepeer.Unavailable
				ssh, failure = newPeerSSH(p)
				if failure == nil {
					ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
					defer cancel()
					cmd := ssh.command(ctx, false, "")
					var data peerBuffer
					cmd.Stdout = &data
					failure = cmd.Run()
					if failure == nil {
						failure = json.Unmarshal(data.Bytes(), &live)
					}
					if failure == nil {
						state = live.checked(p.peerTarget)
					}
				}
				p.State, p.ObservedAt = peerStates[state], time.Now().UTC()
				return state, nil
			case nativepeer.Connect:
				attached = ssh.command(context.Background(), true, live.VM)
				attached.Stdin, attached.Stdout, attached.Stderr = os.Stdin, out, os.Stderr
				return 1, attached.Start()
			}
			return 0, errors.New("unknown peer effect")
		})
	})
	if err != nil {
		if failure != nil {
			return fmt.Errorf("peer observation unavailable (check pinned host key, identity, forced command and connectivity): %w", err)
		}
		return err
	}
	if attached != nil {
		if err := attached.Wait(); err != nil {
			return fmt.Errorf("guarded remote attach ended unsuccessfully: %w", err)
		}
	}
	return nil
}
