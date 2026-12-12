package sessionmap

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/shahzadlone/session-map/internal/nativebay"
	"github.com/shahzadlone/session-map/internal/nativetree"
	"io"
)

const recoveryHelp = `usage: session-map recovery status [--json] [ENTRY]
       session-map recovery verify --key KEY [--source-label LABEL] [--backup-at RFC3339] ENTRY ARCHIVE
       session-map recovery verify --all --key KEY [--source-label LABEL] [--backup-at RFC3339] ARCHIVE
       session-map recovery attest-drill --sha256 DIGEST ENTRY
       session-map recovery record-owner ENTRY
       session-map recovery history ENTRY

Status checks the local Bay registry and private historical evidence. No peer is contacted,
no archive or key is searched for, and no guest is booted. --all records only mapped Bay
projects authenticated in the selected archive. A successful verify is not a restore test.
Use attest-drill only after independently restoring and checking this exact backup/project.
History is private to this map path. --source-label and --backup-at are operator assertions.
`

func (s store) recoveryCommand(args []string, out io.Writer) error {
	if len(args) == 0 || (len(args) == 1 && (args[0] == "--help" || args[0] == "help" || args[0] == "-h")) || (len(args) == 2 && (args[1] == "--help" || args[1] == "-h")) {
		_, err := io.WriteString(out, recoveryHelp)
		return err
	}
	verb, args := args[0], args[1:]
	bad := errors.New("invalid recovery arguments; see recovery --help")
	t, err := s.load()
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	switch verb {
	case "status":
		var id string
		var asJSON bool
		if len(args) == 1 && args[0] == "--json" {
			asJSON = true
		} else if len(args) != 0 {
			id, asJSON, err = nativebay.Request(args)
			if err != nil {
				return bad
			}
		}
		entries := t.Entries
		if id != "" {
			e, err := recoveryEntry(&t, id)
			if err != nil {
				return err
			}
			entries = []entry{e}
		}
		statuses, err := s.recoveryStatuses(entries)
		if err != nil {
			return err
		}
		if asJSON {
			if id != "" {
				return enc.Encode(statuses[id])
			}
			rows := make([]RecoveryStatus, 0, len(statuses))
			for _, e := range entries {
				if q, ok := statuses[e.ID]; ok {
					rows = append(rows, q)
				}
			}
			return enc.Encode(rows)
		}
		if len(statuses) == 0 {
			_, err = fmt.Fprintln(out, "No Bay entries in this map.")
			return err
		}
		for _, e := range entries {
			if q, ok := statuses[e.ID]; ok {
				if err = q.print(out); err != nil {
					return err
				}
			}
		}
		return nil
	case "verify":
		f := flags("recovery verify")
		key := f.String("key", "", "")
		label := f.String("source-label", "", "")
		at := f.String("backup-at", "", "")
		all := f.Bool("all", false, "")
		if f.Parse(args) != nil || *key == "" || (!*all && f.NArg() != 2) || (*all && f.NArg() != 1) {
			return bad
		}
		id := ""
		if !*all {
			id = f.Arg(0)
		}
		r, err := s.recordVerification(&t, id, *key, f.Arg(f.NArg()-1), *label, *at, *all)
		if err != nil {
			return err
		}
		return enc.Encode(r)
	case "attest-drill":
		f := flags("recovery attest-drill")
		digest := f.String("sha256", "", "")
		if f.Parse(args) != nil || f.NArg() != 1 || !nativetree.Digest(*digest) {
			return bad
		}
		e, err := recoveryEntry(&t, f.Arg(0))
		if err != nil {
			return err
		}
		d, err := s.attestDrill(e, *digest)
		if err != nil {
			return err
		}
		return enc.Encode(d)
	case "record-owner", "history":
		if len(args) != 1 {
			return bad
		}
		e, err := recoveryEntry(&t, args[0])
		if err != nil {
			return err
		}
		if verb == "record-owner" {
			o, err := s.recordOwner(e)
			if err != nil {
				return err
			}
			return enc.Encode(o)
		}
		l, err := s.readRecoveryLedger()
		if err != nil {
			return err
		}
		h := struct {
			Entry         string            `json:"entry"`
			Project       string            `json:"project"`
			Verifications []RecoveryReceipt `json:"verifications"`
			Drills        []RecoveryDrill   `json:"operator_drills"`
			Owners        []RecoveryOwner   `json:"local_owner_observations"`
		}{Entry: e.ID, Project: e.Bay, Verifications: []RecoveryReceipt{}, Drills: []RecoveryDrill{}, Owners: []RecoveryOwner{}}
		for _, v := range l.Verifications {
			if v.Entries[e.ID] == e.Bay {
				h.Verifications = append(h.Verifications, v.Receipt)
			}
		}
		for _, d := range l.Drills {
			if d.Entry == e.ID && d.Project == e.Bay {
				h.Drills = append(h.Drills, d)
			}
		}
		for _, o := range l.Owners {
			if o.Entry == e.ID && o.Project == e.Bay {
				h.Owners = append(h.Owners, o)
			}
		}
		return enc.Encode(h)
	default:
		return bad
	}
}
