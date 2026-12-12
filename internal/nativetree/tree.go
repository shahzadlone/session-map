// Package nativetree marshals portable map data for the Vive tree algorithms.
package nativetree

/*
#cgo CFLAGS: -I${SRCDIR}/../viveruntime
#include "api.h"
*/
import "C"

import (
	"encoding/binary"
	"errors"
	"fmt"
	"unsafe"
)

type Entry struct {
	ID     string `json:"id"`
	Parent string `json:"parent,omitempty"`
	Name   string `json:"name"`
	Order  uint16 `json:"order,omitempty"`
	Kind   string `json:"kind"`
	Bay    string `json:"bay_id,omitempty"`
	Repo   string `json:"repo,omitempty"`
	Digest string `json:"recipe_sha256,omitempty"`
}

func data(b []byte) *C.uint8_t { return (*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(b))) }
func text(s string) *C.uint8_t { return (*C.uint8_t)(unsafe.Pointer(unsafe.StringData(s))) }
func flag(v bool) C.uint64_t {
	if v {
		return 1
	}
	return 0
}
func EntryID(s string) bool { return bool(C.vive_sm_tree_entry_id(text(s), C.size_t(len(s)))) }
func BayID(s string) bool   { return bool(C.vive_sm_tree_bay_id(text(s), C.size_t(len(s)))) }
func Digest(s string) bool  { return bool(C.vive_sm_tree_digest(text(s), C.size_t(len(s)))) }

// Tokens encode only byte equality. Duplicate detection, kind checks, parent
// resolution and ancestry all use the native pass, not the string interner.
type symbols map[string]uint32

func (s symbols) token(key string) uint32 {
	if key == "" {
		return 0
	}
	if id := s[key]; id != 0 {
		return id
	}
	id := uint32(len(s) + 1)
	s[key] = id
	return id
}

type Map struct {
	syms symbols
	rows []byte
	byID []byte // native row numbers, one-based; zero is absent
}

func appendWord(b []byte, x uint32) []byte { return binary.LittleEndian.AppendUint32(b, x) }

// Validate consumes parser/Unicode facts supplied by the host and returns an
// index only if every row and every parent chain passed. It is immutable.
func Validate(version int, entries []Entry, cleanName, publicRepo func(string) bool) (*Map, error) {
	if !bool(C.vive_sm_tree_map_shape(C.uint64_t(version), flag(entries != nil), C.uint64_t(len(entries)))) {
		return nil, errors.New("expected a version 1 map with an entries array (maximum 10000 entries)")
	}
	n := len(entries)
	m := &Map{syms: make(symbols, n), rows: make([]byte, 0, 28*n)}
	var pool []byte
	bounds := make([]byte, 8, 4*(n+2)) // token zero spells [0, 0)
	intern := func(s string) uint32 {
		before := len(m.syms)
		tok := m.syms.token(s)
		if len(m.syms) != before {
			pool = append(pool, s...)
			bounds = appendWord(bounds, uint32(len(pool)))
		}
		return tok
	}
	for _, e := range entries {
		var kind, repo uint32
		switch e.Kind {
		case "group":
			kind = 1
		case "local":
			kind = 2
		case "container":
			kind = 3
		case "bay":
			kind = 4
		}
		if e.Repo != "" {
			repo = 1
			if publicRepo(e.Repo) {
				repo = 2
			}
		}
		for _, field := range [...]uint32{intern(e.ID), intern(e.Parent), intern(e.Bay), intern(e.Digest), kind, uint32(flag(cleanName(e.Name))), repo} {
			m.rows = appendWord(m.rows, field)
		}
	}
	count := len(m.syms) + 1
	m.byID = make([]byte, 4*count)
	bays := make([]byte, count)
	var problem C.uint64_t
	if !bool(C.vive_sm_tree_validate(data(m.rows), C.size_t(len(m.rows)), data(pool), C.size_t(len(pool)), data(bounds), C.size_t(len(bounds)), data(m.byID), C.size_t(len(m.byID)), data(bays), C.size_t(len(bays)), &problem)) {
		return nil, errors.New("native tree validation refused map")
	}
	if problem == 0 {
		return m, nil
	}
	e := &entries[int(problem/16)]
	switch problem % 16 {
	case 1:
		return nil, fmt.Errorf("invalid entry ID or name: %q", e.ID)
	case 2:
		return nil, fmt.Errorf("duplicate entry %q", e.ID)
	case 3:
		return nil, errors.New("bay_id, repo and recipe_sha256 belong only on Bay entries")
	case 4:
		return nil, fmt.Errorf("invalid or duplicate Bay ID %q", e.Bay)
	case 5:
		return nil, errors.New("portable recipe requires both a public HTTPS repo URL and a lowercase SHA-256")
	case 6:
		return nil, fmt.Errorf("unknown kind %q", e.Kind)
	case 7:
		return nil, fmt.Errorf("missing group parent for %q", e.Name)
	case 8:
		return nil, errors.New("map contains a cycle or exceeds 64 nested groups")
	default:
		return nil, errors.New("unknown native tree validation error")
	}
}

func (m *Map) Index(id string) int {
	return int(binary.LittleEndian.Uint32(m.byID[4*m.syms[id]:])) - 1
}

// CheckInventory runs before map I/O, including collision checks involving
// source projects that have no route in the portable map.
func CheckInventory(kind, destination, prefix string, projects []string) error {
	if !bool(C.vive_sm_tree_inventory_shape(flag(kind == "backup"), flag(destination != ""), C.uint64_t(len(projects)))) {
		return errors.New("expected a backup inventory from bay verify; moves keep their original project IDs")
	}
	syms := make(symbols, 2*len(projects))
	rows := make([]byte, 0, 8*len(projects))
	for _, id := range projects {
		var orig, target uint32
		if bool(C.vive_sm_tree_fork_id(text(prefix), C.size_t(len(prefix)), text(id), C.size_t(len(id)))) {
			orig = syms.token(id)
			target = syms.token(prefix + id)
		}
		rows = appendWord(appendWord(rows, orig), target)
	}
	seen := make([]byte, len(syms)+1)
	var problem C.uint64_t
	if !bool(C.vive_sm_tree_inventory(data(rows), C.size_t(len(rows)), data(seen), C.size_t(len(seen)), &problem)) {
		return errors.New("native inventory validation refused projects")
	}
	switch problem % 16 {
	case 0:
		return nil
	case 1:
		return fmt.Errorf("invalid, duplicate or oversized fork ID for %q", projects[int(problem/16)])
	case 2:
		return errors.New("fork ID collides with a source project")
	default:
		return errors.New("unknown native inventory validation error")
	}
}

// Fork compacts the source slice in order according to the native decision
// for each row. It neither changes disk state nor consults local approvals.
func (m *Map) Fork(entries []Entry, prefix string, projects []string) ([]Entry, error) {
	ids := make([]byte, 0, 4*len(projects))
	for _, id := range projects {
		ids = appendWord(ids, m.syms[id])
	}
	wanted, keep := make([]byte, len(m.syms)+1), make([]byte, len(entries))
	var matched C.uint64_t
	if !bool(C.vive_sm_tree_select_fork(data(m.rows), C.size_t(len(m.rows)), data(m.byID), C.size_t(len(m.byID)), data(ids), C.size_t(len(ids)), data(wanted), C.size_t(len(wanted)), data(keep), C.size_t(len(keep)), &matched)) {
		return nil, errors.New("native fork selection refused map")
	}
	if matched == 0 {
		return nil, errors.New("no Bay entry in this map matches the backup")
	}
	out := entries[:0]
	for i, action := range keep {
		switch action {
		case 0:
			continue
		case 2:
			entries[i].Bay, entries[i].Repo, entries[i].Digest = prefix+entries[i].Bay, "", ""
		}
		out = append(out, entries[i])
	}
	return out, nil
}

type BindingFacts struct {
	ID, Bay, Digest                             string
	Container, ValidContainer, Recipe           bool
	AbsoluteRecipe, PublicRepo, Thread          bool
	DirPresent, AbsoluteDir, Argv, AbsoluteArgv bool
}

func pathState(present, absolute bool) C.uint64_t { return flag(present) + flag(absolute) }

func (f BindingFacts) Validate() error {
	var problem C.uint64_t
	if !bool(C.vive_sm_tree_binding_approval(text(f.ID), C.size_t(len(f.ID)), text(f.Bay), C.size_t(len(f.Bay)), text(f.Digest), C.size_t(len(f.Digest)), flag(f.Container), flag(f.ValidContainer), flag(f.Recipe), flag(f.AbsoluteRecipe), flag(f.PublicRepo), flag(f.Thread), pathState(f.DirPresent, f.AbsoluteDir), pathState(f.Argv, f.AbsoluteArgv), &problem)) {
		return errors.New("native binding validation refused approval")
	}
	switch problem {
	case 0:
		return nil
	case 1:
		return errors.New("invalid binding ID")
	case 2:
		return errors.New("invalid container approval")
	case 3:
		return errors.New("invalid recipe approval")
	case 4:
		return errors.New("invalid binding")
	default:
		return errors.New("unknown native binding validation error")
	}
}
