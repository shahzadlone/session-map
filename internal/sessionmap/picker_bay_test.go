package sessionmap

import "testing"

// Rank a Bay reference, inspect its unavailable checkpoint without involving
// a real Bay binary, then move and remove only the mapping.
func TestPickerBayLibraryLifecycle(t *testing.T) {
	s := sandbox(t)
	g := run(t, s, "add", "group", "Tools")
	p := startPane(t, s, "")
	p.until(t, "ID "+g)
	p.send(t, "mbAlpha\rproject-a\r\ry")
	p.until(t, "Library updated")
	p.send(t, "\x1b")
	p.until(t, "unavailable] Alpha")
	tr, err := s.load()
	if err != nil {
		t.Fatal(err)
	}
	id := tr.Entries[1].ID
	p.send(t, "mt3\ry")
	p.until(t, "Library updated")
	p.send(t, "\x1b")
	p.until(t, "ID "+id)
	p.send(t, "c")
	p.until(t, "Checkpoint unavailable")
	p.send(t, "w")
	p.until(t, "Record local owner?")
	p.send(t, "\x1b")
	p.until(t, "ID "+id)
	p.send(t, "mp1\ry")
	p.until(t, "Library updated")
	tr, err = s.load()
	if err != nil {
		t.Fatal(err)
	}
	e := tr.Entries[tr.index(id)]
	if e.Bay != "project-a" || e.Parent != g || e.Order != 3 {
		t.Fatal(e)
	}
	p.send(t, "\x1b")
	p.until(t, "ID "+g)
	p.send(t, "lj")
	p.until(t, "ID "+id)
	p.send(t, "md")
	p.until(t, "Remove entry and revoke")
	p.send(t, "\r")
	p.until(t, "Review library change")
	tr, err = s.load()
	if err != nil || tr.index(id) < 0 {
		t.Fatal("Enter removed entry", err)
	}
	p.send(t, "y")
	p.until(t, "Library updated")
	p.send(t, "\x1b")
	p.until(t, "ID "+g)
	p.send(t, "q")
	p.finish(t)
	tr, err = s.load()
	if err != nil || tr.index(id) >= 0 || tr.index(g) < 0 {
		t.Fatal(tr, err)
	}
}
