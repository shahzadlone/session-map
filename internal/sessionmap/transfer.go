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
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/shahzadlone/session-map/internal/nativetransfer"
	"github.com/shahzadlone/session-map/internal/nativetree"
)

const transferUsage = `usage: transfer plan|apply backup|prepare-move|fork|restore|accept-move --projects ID[,ID...] --archive FILE --key-file FILE [--fork NEW_ID | --fork-prefix PREFIX] [--owner DEST_OWNER] [--map-out NEW_MAP] [--confirm SHA256]`

type transferPlan struct {
	Operation            string   `json:"operation"`
	Bay                  string   `json:"bay_cli"`
	Registry             string   `json:"registry_owner"`
	Owner                string   `json:"destination_owner,omitempty"`
	Archive              string   `json:"archive"`
	ArchiveDigest        string   `json:"archive_sha256,omitempty"`
	Projects             []string `json:"projects"`
	Targets              []string `json:"target_ids,omitempty"`
	SourcePhase          string   `json:"source_phase,omitempty"`
	Generation           uint64   `json:"source_generation,omitempty"`
	SourceDigest         string   `json:"source_record_sha256,omitempty"`
	SourceMap            string   `json:"template_map,omitempty"`
	MapOut               string   `json:"new_map,omitempty"`
	MapDigest            string   `json:"new_map_sha256,omitempty"`
	DestinationDirectory string   `json:"destination_directory_identity"`
	Effects              string   `json:"effects"`
}
type coldTransfer struct {
	store
	ctx                                       context.Context
	plan                                      transferPlan
	op                                        int
	keyFile, fork, prefix, confirm            string
	apply                                     bool
	keyDir, stage, copyPath, fdPath, destName string
	destFD, keyFD                             *os.File
	keyHash                                   [32]byte
	inv                                       struct {
		Kind        string   `json:"kind"`
		Destination string   `json:"destination_owner"`
		Projects    []string `json:"projects"`
	}
	routed tree
}

func sumTransfer(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func (s store) transferCommand(args []string, out io.Writer) error {
	if len(args) == 1 && (args[0] == "help" || args[0] == "--help") {
		_, e := fmt.Fprintln(out, transferUsage)
		return e
	}
	if len(args) < 2 || (args[0] != "plan" && args[0] != "apply") {
		return errors.New(transferUsage)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGHUP, os.Interrupt, syscall.SIGTERM)
	defer stop()
	x := coldTransfer{store: s, ctx: ctx, apply: args[0] == "apply"}
	defer x.close()
	p := &x.plan
	p.Operation = args[1]
	f := flags("transfer")
	ids := f.String("projects", "", "")
	f.StringVar(&p.Archive, "archive", "", "")
	f.StringVar(&x.keyFile, "key-file", "", "")
	f.StringVar(&p.MapOut, "map-out", "", "")
	f.StringVar(&x.fork, "fork", "", "")
	f.StringVar(&x.prefix, "fork-prefix", "", "")
	f.StringVar(&p.Owner, "owner", "", "")
	f.StringVar(&x.confirm, "confirm", "", "")
	if e := f.Parse(args[2:]); e != nil || f.NArg() != 0 {
		return errors.New(transferUsage)
	}
	p.Projects = strings.Split(*ids, ",")
	slices.Sort(p.Projects)
	x.op = nativetransfer.Operation(p.Operation, len(p.Projects), x.keyFile, p.Archive, p.MapOut, x.fork, x.prefix, p.Owner)
	if x.op == 0 || x.apply != (x.confirm != "") || x.apply && !nativetree.Digest(x.confirm) {
		return errors.New(transferUsage)
	}
	for i, id := range p.Projects {
		if !nativetree.BayID(id) || i > 0 && id == p.Projects[i-1] {
			return errors.New("select unique, valid Bay project IDs")
		}
	}
	if p.Owner != "" && !validEntryID(p.Owner) {
		return errors.New("expected destination's 32-character lowercase hex Bay owner")
	}
	if x.fork != "" && (!nativetree.BayID(x.fork) || x.fork == p.Projects[0]) {
		return errors.New("fork requires a new valid Bay ID distinct from its source")
	}
	if x.prefix != "" {
		if e := nativetree.CheckInventory("backup", "", x.prefix, p.Projects); e != nil {
			return e
		}
	}
	var e error
	p.Archive, e = transferPath(p.Archive)
	if e != nil {
		return e
	}
	if p.MapOut != "" {
		p.MapOut, e = transferPath(p.MapOut)
		if e != nil {
			return e
		}
		p.SourceMap = s.path
		if p.MapOut == p.SourceMap || p.MapOut == p.Archive {
			return errors.New("map output must be separate from archive and template")
		}
	}
	p.Bay, e = bayPath()
	if e != nil {
		return e
	}
	var digest string
	for state := 0; ; {
		state = nativetransfer.Next(x.op, state, x.apply, x.confirm != "" && x.confirm == digest)
		switch state {
		case 0:
			return errors.New("review digest does not match the current plan; no transfer applied")
		case 1:
			e = x.pinKey()
		case 2:
			if e = x.pinArchive(); e == nil {
				var b []byte
				b, e = x.bay(true, "verify", "--key", transferKeyArg, x.copyPath)
				if e == nil {
					e = json.Unmarshal(b, &x.inv)
				}
			}
		case 3:
			e = x.registry()
		case 4:
			e = x.routeMap()
		case 5:
			var b []byte
			b, e = json.Marshal(p)
			if e == nil {
				h := sha256.New()
				h.Write([]byte("smap.transfer.v1\x00"))
				h.Write(b)
				h.Write(x.keyHash[:])
				digest = hex.EncodeToString(h.Sum(nil))
			}
		case 6:
			_, e = x.bay(false, "export", "--key", transferKeyArg, "--out", filepath.Join("/proc/self/fd/4", x.destName), p.Projects[0])
		case 7:
			_, e = x.bay(false, "move", "--to", p.Owner, "--key", transferKeyArg, "--out", filepath.Join("/proc/self/fd/4", x.destName), p.Projects[0])
			if e != nil {
				return fmt.Errorf("%w; source may be retired: inspect Bay; retry only to the same owner and an unused output", e)
			}
		case 8:
			a := []string{"import", "--key", transferKeyArg}
			if x.fork != "" {
				a = append(a, "--fork", x.fork)
			}
			if x.prefix != "" {
				a = append(a, "--fork-prefix", x.prefix)
			}
			_, e = x.bay(false, append(a, x.copyPath)...)
			if e != nil {
				return fmt.Errorf("%w; no map published; inspect Bay for partial import receipts before recovery", e)
			}
		case 9:
			e = publish(x.fdPath, x.routed, true)
			if e != nil {
				return fmt.Errorf("Bay import succeeded but map publication failed: %w; inspect destination before retrying", e)
			}
		case 10:
			return json.NewEncoder(out).Encode(struct {
				Plan    *transferPlan `json:"plan"`
				SHA     string        `json:"confirm_sha256"`
				Applied bool          `json:"applied"`
			}{p, digest, x.apply})
		}
		if e != nil {
			return e
		}
	}
}

const transferKeyArg = "/proc/self/fd/3/key"

func (x *coldTransfer) bay(capture bool, args ...string) ([]byte, error) {
	if args[0] != "verify" {
		if !bayRegistryReady("") {
			return nil, errors.New("no initialized local Bay registry; select the intended BAY_HOME and run bay init explicitly first")
		}
	}
	cmd := exec.CommandContext(x.ctx, x.plan.Bay, args...)
	cmd.ExtraFiles = []*os.File{x.keyFD}
	if x.destFD != nil {
		cmd.ExtraFiles = append(cmd.ExtraFiles, x.destFD)
	}
	var buf cappedOutput
	if capture {
		cmd.Stdout = &buf
	}
	if e := cmd.Run(); e != nil {
		return nil, fmt.Errorf("Bay %s failed: %w", args[0], e)
	}
	return buf.buf.Bytes(), nil
}
func (x *coldTransfer) registry() error {
	p := &x.plan
	raw, e := x.bay(true, "owner")
	if e != nil {
		return e
	}
	p.Registry = strings.TrimSpace(string(raw))
	if !validEntryID(p.Registry) {
		return errors.New("invalid Bay registry owner")
	}
	if x.op >= 3 {
		slices.Sort(x.inv.Projects)
		if !nativetransfer.Accept(x.op, x.inv.Kind, slices.Equal(p.Projects, x.inv.Projects), x.inv.Destination, p.Owner, p.Registry) {
			return errors.New("verified archive kind, complete inventory, or destination owner does not match request")
		}
		for _, id := range p.Projects {
			target := x.prefix + id
			if x.fork != "" {
				target = x.fork
			}
			p.Targets = append(p.Targets, target)
		}
	}
	raw, e = x.bay(true, "list", "--json")
	if e != nil {
		return e
	}
	var rows []json.RawMessage
	if e = json.Unmarshal(raw, &rows); e != nil || rows == nil {
		return errors.New("invalid Bay project list")
	}
	for _, row := range rows {
		var r struct {
			ID, Phase, Parent, Destination, Owner string
			Generation                            uint64
		}
		if e = json.Unmarshal(row, &r); e != nil {
			return e
		}
		if x.op >= 3 {
			if slices.Contains(p.Targets, r.ID) {
				return fmt.Errorf("target %q already registered; refusing import", r.ID)
			}
			continue
		}
		if r.ID != p.Projects[0] {
			continue
		}
		if !nativetransfer.Source(x.op, r.Phase, r.Parent, r.Destination, r.Owner, p.Registry, p.Owner) {
			return errors.New("Bay source must be a stopped, locally owned non-worker (or a retired retry to the original destination)")
		}
		p.SourceDigest = sumTransfer(row)
		p.Generation = r.Generation
		p.SourcePhase = r.Phase
	}
	if x.op <= 2 {
		if p.SourceDigest == "" {
			return errors.New("selected project absent from Bay registry")
		}
		p.Effects = "Create new encrypted cold backup; original writer retained. No stop or launch."
		if x.op == 2 {
			p.Effects = "Bay retires the source writer before publishing a destination-bound archive; even publication failure may leave source retired. No copy or remote import."
		}
		return x.destination(p.Archive)
	}
	p.Effects = "Bay imports private disk(s) to new independent fork ID(s), generation 1, with networking off. Native restore may boot offline briefly, then stops. No session launch, grants or bindings. Publish separate map after success only."
	if x.op == 5 {
		p.Effects = "Bay accepts the owner-bound handoff at its original ID and successor generation with networking off. Native restore may boot offline briefly, then stops. No session launch, grants or bindings. Publish separate map after success only."
	}
	return nil
}
func (x *coldTransfer) routeMap() error {
	p := &x.plan
	dst, e := locations(p.MapOut)
	if e != nil {
		return e
	}
	if e = x.destination(p.MapOut); e != nil {
		return e
	}
	if x.apply {
		if e = syscall.Flock(int(x.destFD.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
			return e
		}
		if e = transferUnused(x.fdPath); e != nil {
			return e
		}
	}
	if e = transferUnused(dst.bindingsPath()); e != nil {
		return errors.New("new map path has existing or inaccessible local approvals; choose a fresh map path")
	}
	t, e := x.load()
	if errors.Is(e, os.ErrNotExist) {
		t = tree{Version: 1}
	} else if e != nil {
		return e
	}
	matched := false
	for _, v := range t.Entries {
		if v.Kind == "bay" && slices.Contains(p.Projects, v.Bay) {
			matched = true
			break
		}
	}
	if matched {
		t.Entries, e = t.indexed.Fork(t.Entries, "", p.Projects)
		if e != nil {
			return e
		}
	} else {
		t.Entries = nil
	}
	routed := make(map[string]bool, len(p.Targets))
	for i := range t.Entries {
		v := &t.Entries[i]
		if v.Kind == "bay" {
			j, _ := slices.BinarySearch(p.Projects, v.Bay)
			v.Bay = p.Targets[j]
			routed[v.Bay] = true
		}
	}
	for _, target := range p.Targets {
		if !routed[target] {
			id := sumTransfer([]byte("transfer-route:" + p.Registry + ":" + target))[:32]
			t.Entries = append(t.Entries, entry{ID: id, Name: target, Kind: "bay", Bay: target})
		}
	}
	if e = t.validate(); e != nil {
		return e
	}
	for _, v := range t.Entries {
		for _, pin := range [...]string{dst.peerPinPath(v.ID), dst.presenterPath(v.ID)} {
			if e = transferUnused(pin); e != nil {
				return errors.New("new map path has a stale or inaccessible route approval; choose a fresh map path")
			}
		}
	}
	b, e := json.MarshalIndent(t, "", "  ")
	if e != nil {
		return e
	}
	if len(b)+1 > maxBytes {
		return errors.New("new map exceeds size limit")
	}
	p.MapDigest = sumTransfer(append(b, '\n'))
	x.routed = t
	return nil
}
