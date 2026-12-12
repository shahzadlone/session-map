package sessionmap

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/shahzadlone/session-map/internal/nativeimportmap"
	"github.com/shahzadlone/session-map/internal/nativetree"
)

const importMapUsage = "import-map [--json] [--apply --digest SHA256] FILE\nimport-map --from-bay [--parent GROUP] [--json] [--apply --digest SHA256]"

type importMapRow struct {
	entry
	Action string `json:"action"`
}

type importMapReview struct {
	Digest  string         `json:"digest"`
	Entries []importMapRow `json:"entries"`
}

func (s store) importMap(args []string, out io.Writer) error {
	f := flags("import-map")
	jsonOut := f.Bool("json", false, "print structured review")
	apply := f.Bool("apply", false, "apply the reviewed batch")
	digest := f.String("digest", "", "reviewed import digest")
	fromBay := f.Bool("from-bay", false, "read enrolled projects from local Bay")
	parent := f.String("parent", "", "group for newly mapped Bay projects")
	if err := f.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			_, err = fmt.Fprintln(out, importMapUsage+"\nWithout --apply, preview every mapping without writing files. Apply only with the digest from that preview.")
			return err
		}
		return err
	}
	if (!*fromBay && (f.NArg() != 1 || *parent != "")) || (*fromBay && f.NArg() != 0) || (!*apply && *digest != "") {
		return errors.New(importMapUsage)
	}
	var review importMapReview
	var err error
	if *fromBay && *apply {
		review, err = s.applyBayImport(*parent, *digest)
	} else if *fromBay {
		review, err = s.reviewBayImport(*parent)
	} else if *apply {
		review, err = s.applyImport(f.Arg(0), *digest)
	} else {
		review, err = s.reviewImport(f.Arg(0))
	}
	if err != nil {
		return err
	}
	if *jsonOut {
		return json.NewEncoder(out).Encode(review)
	}
	mode := "Preview"
	if *apply {
		mode = "Applied"
	}
	if _, err := fmt.Fprintf(out, "%s digest: %s\n", mode, review.Digest); err != nil {
		return err
	}
	for _, row := range review.Entries {
		if _, err := fmt.Fprintf(out, "%s %s %s name=%+q parent=%q order=%d bay_id=%q repo=%q recipe_sha256=%q\n", row.Action, row.Kind, row.ID, row.Name, row.Parent, row.Order, row.Bay, row.Repo, row.Digest); err != nil {
			return err
		}
	}
	return nil
}

func (s store) reviewImport(path string) (importMapReview, error) {
	return s.importTransaction(importMapSource{file: path}, "")
}

func (s store) applyImport(path, digest string) (importMapReview, error) {
	return s.applyReviewedImport(importMapSource{file: path}, digest)
}

type importMapSource struct {
	file, parent string
	fromBay      bool
}

func (s store) reviewBayImport(parent string) (importMapReview, error) {
	return s.importTransaction(importMapSource{fromBay: true, parent: parent}, "")
}

func (s store) applyBayImport(parent, digest string) (importMapReview, error) {
	return s.applyReviewedImport(importMapSource{fromBay: true, parent: parent}, digest)
}

func (s store) applyReviewedImport(source importMapSource, digest string) (importMapReview, error) {
	if !nativetree.Digest(digest) {
		return importMapReview{}, errors.New("--apply requires --digest with the complete lowercase SHA-256 from a preview")
	}
	return s.importTransaction(source, digest)
}

// The map and all supported authority writers share this directory lock. Do not
// hold it while prompting or writing the report to a potentially slow client.
func (s store) importTransaction(source importMapSource, digest string) (importMapReview, error) {
	dir, err := s.lockDirectory()
	if err != nil {
		return importMapReview{}, err
	}
	defer dir.Close()
	base, err := s.load()
	if err != nil {
		return importMapReview{}, err
	}
	bays := make(map[string]int)
	for i, e := range base.Entries {
		if e.Kind == "bay" {
			bays[e.Bay] = i
		}
	}
	var candidate tree
	if source.fromBay {
		candidate, err = s.enrolledCandidate(&base, bays, source.parent)
	} else if err = readJSON(source.file, &candidate, false); err == nil {
		// A portable fragment must not get a missing parent, valid shape, or
		// identity from the destination (or from a subset selected in a UI).
		err = candidate.validate()
	}
	if err != nil {
		return importMapReview{}, err
	}
	facts, err := s.importFacts(base, candidate, bays)
	if err != nil {
		return importMapReview{}, err
	}
	additions, err := nativeimportmap.Classify(len(base.Entries), facts)
	if err != nil {
		return importMapReview{}, err
	}
	// Domain-separated, self-delimiting JSON values. Review binds the logical
	// maps (including all metadata and row order), and the destination path.
	h := sha256.New()
	if source.fromBay {
		fmt.Fprintf(h, "session-map/import-map/from-bay/v1\n%s\n", source.parent)
	} else {
		io.WriteString(h, "session-map/import-map/v1\n")
	}
	encoder := json.NewEncoder(h)
	for _, value := range []any{s.path, &base, &candidate} {
		if err := encoder.Encode(value); err != nil {
			return importMapReview{}, err
		}
	}
	reviewed := hex.EncodeToString(h.Sum(nil))
	publish, err := nativeimportmap.Publish(digest != "", digest == reviewed, additions)
	if err != nil {
		return importMapReview{}, err
	}
	review := importMapReview{Digest: reviewed, Entries: make([]importMapRow, len(facts))}
	base.Entries = slices.Grow(base.Entries, additions)
	for i, add := range facts {
		e := candidate.Entries[i]
		action := "unchanged"
		if add != 0 {
			action = "add"
			base.Entries = append(base.Entries, e)
		}
		review.Entries[i] = importMapRow{e, action}
	}
	if source.fromBay && additions != 0 {
		// Registry candidates refer to groups already in the destination. This
		// validates the complete result, including depth and generated-ID clashes.
		if err := base.validate(); err != nil {
			return importMapReview{}, err
		}
	}
	if publish {
		if err := save(s.path, &base); err != nil {
			return importMapReview{}, err
		}
	} else if additions != 0 {
		// Account for the publisher's indented encoding and final newline. A
		// preview must not offer a merge that cannot fit in a portable map.
		b, err := json.MarshalIndent(&base, "", "  ")
		if err != nil {
			return importMapReview{}, err
		}
		if len(b)+1 > maxBytes {
			return importMapReview{}, errors.New("merged map exceeds the portable file size limit")
		}
	}
	return review, nil
}

func (s store) enrolledCandidate(base *tree, mapped map[string]int, parent string) (tree, error) {
	if parent != "" {
		i := base.index(parent)
		if i < 0 || base.Entries[i].Kind != "group" {
			return tree{}, errors.New("--parent must identify an existing map group")
		}
	}
	// Bay opens its registry with create semantics, even for list. Do not
	// invoke it against a missing/incomplete registry. No doctor/plan calls.
	if !bayRegistryReady("") {
		return tree{}, errors.New("an initialized local Bay registry is required for --from-bay")
	}
	type registration struct {
		Version    int    `json:"version"`
		ID         string `json:"id"`
		Owner      string `json:"owner"`
		Generation uint64 `json:"generation"`
		Phase      string `json:"phase"`
	}
	var rows []registration
	if err := bayJSON(&rows, "list", "--json"); err != nil {
		return tree{}, fmt.Errorf("reading enrolled Bay projects: %w", err)
	}
	if rows == nil || len(rows) > 10000 {
		return tree{}, errors.New("expected a Bay project array with at most 10000 entries")
	}
	slices.SortFunc(rows, func(a, b registration) int { return cmp.Compare(a.ID, b.ID) })
	candidate := tree{Version: 1, Entries: make([]entry, len(rows))}
	for i, r := range rows {
		index, ok := mapped[r.ID]
		keep, err := nativeimportmap.RegistryRow(r.Version, nativetree.BayID(r.ID), validEntryID(r.Owner) && r.Owner == rows[0].Owner,
			r.Generation, i != 0 && rows[i-1].ID == r.ID, ok, r.Phase)
		if err != nil {
			return tree{}, err
		}
		if keep {
			candidate.Entries[i] = base.Entries[index]
		} else {
			// A domain-separated map-specific 128-bit stable identity. Occupied
			// IDs and any stale machine-local authority fail the common checks.
			sum := sha256.Sum256([]byte("session-map/enrolled-id/v1\x00" + s.path + "\x00" + r.ID))
			candidate.Entries[i] = entry{ID: hex.EncodeToString(sum[:16]), Kind: "bay", Parent: parent, Name: r.ID, Bay: r.ID}
		}
	}
	return candidate, nil
}

func (s store) importFacts(base, candidate tree, bays map[string]int) ([]byte, error) {
	private := true
	if err := s.checkPrivate(false); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		private = false
	}
	var bindings map[string]binding
	if private {
		var err error
		bindings, err = s.bindings()
		if err != nil {
			return nil, err
		}
	}
	facts := make([]byte, len(candidate.Entries))
	for i, e := range candidate.Entries {
		if e.Kind == "bay" || e.Kind == "group" {
			facts[i] |= nativeimportmap.Shareable
		}
		if _, occupied := bays[e.Bay]; occupied {
			facts[i] |= nativeimportmap.BayOccupied
		}
		if j := base.index(e.ID); j >= 0 {
			facts[i] |= nativeimportmap.Present
			if base.Entries[j] == e {
				facts[i] |= nativeimportmap.Identical
			}
		} else if private {
			if _, ok := bindings[e.ID]; ok {
				facts[i] |= nativeimportmap.PrivateAuthority
			}
			// Even a dangling symlink or unreadable old pin is not absence. Do
			// not parse, activate, clear, or overwrite a stale capability.
			for _, path := range [...]string{s.presenterPath(e.ID), s.peerPinPath(e.ID)} {
				if _, err := os.Lstat(path); err == nil {
					facts[i] |= nativeimportmap.PrivateAuthority
				} else if !errors.Is(err, os.ErrNotExist) {
					return nil, err
				}
			}
		}
	}
	return facts, nil
}
