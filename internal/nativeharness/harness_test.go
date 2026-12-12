package nativeharness

import (
	"errors"
	"testing"
)

func TestExistingOrFailedAuthorizationNeverWrites(t *testing.T) {
	refusal := errors.New("native selector cannot prove the selected journal")
	for _, c := range []struct {
		prior    uint64
		fail     Effect
		wantErr  bool
		wantSave bool
	}{{2, 0, true, false}, {1, 0, false, false}, {0, Verify, true, false}, {0, 0, false, true}} {
		saved := false
		err := BindSession(func(op Effect) (uint64, error) {
			switch {
			case op == c.fail:
				return 0, refusal
			case op == Prior:
				return c.prior, nil
			case op == Save:
				saved = true
			}
			return 1, nil
		})
		if (err != nil) != c.wantErr || saved != c.wantSave {
			t.Errorf("%+v: save=%v err=%v", c, saved, err)
		}
	}
}
func TestLocalExactShapeRequiresFullNativeIdentity(t *testing.T) {
	id := "01912345-6789-7abc-8123-456789abcdef"
	const p = "/sandbox/session.jsonl"
	for _, c := range []struct {
		name, id, path   string
		local, omp, want bool
	}{{"pi", id, p, true, false, true}, {"codex", id, p, true, false, true}, {"claude", id, p, true, false, true}, {"omp", id, p, true, false, false}, {"pi", id[:8], p, true, false, false}, {"pi", id, p, false, false, false}, {"claude", id, p, true, true, false}, {"codex", id, "./selected", true, false, false}, {"", "", p, true, false, false}} {
		if got := ValidShape(c.name, c.id, c.path, c.local, c.omp); got != c.want {
			t.Errorf("%+v: got %t", c, got)
		}
	}
}
