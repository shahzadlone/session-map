package nativeapp

import (
	"errors"
	"strings"
	"testing"
)

func TestStaleApprovalCannotBecomeOpen(t *testing.T) {
	for _, tc := range []struct {
		kind, current                                string
		loaded, exists, container, thread, dir, argv bool
		want                                         Selection
	}{
		{"local", "bay", true, true, true, true, true, true, StaleTarget},
		{"local", "local", false, true, true, true, true, true, LoadApproval},
		{"local", "local", true, true, true, true, true, false, StaleLocal},
		{"local", "local", true, true, true, false, true, true, StaleLocal},
		{"local", "local", true, true, true, true, false, true, StaleLocal},
		{"local", "local", true, false, true, true, true, true, StaleLocal},
		{"local", "local", true, true, false, true, true, true, OpenRoute},
		{"container", "container", true, false, true, true, true, true, StaleContainer},
		{"container", "container", true, true, false, true, true, true, StaleContainer},
		{"container", "container", true, true, true, false, false, false, OpenContainer},
		{"bay", "bay", false, false, false, false, false, false, OpenRoute},
	} {
		if got := SelectionAction(tc.kind, strings.Clone(tc.current), "", "", tc.loaded, tc.exists, tc.container, tc.thread, tc.dir, tc.argv); got != tc.want {
			t.Errorf("%+v => %v", tc, got)
		}
	}
	if got := SelectionAction("bay", "bay", "prod", "test", false, false, false, false, false, false); got != StaleTarget {
		t.Fatalf("replaced Bay route: %v", got)
	}
}

// A portable retarget must never be published if the host could not revoke
// its old machine approval. Callers also need the actual error to recover.
func TestFailedRevocationStopsPublication(t *testing.T) {
	denied := errors.New("cannot update private approvals")
	revoked, published := false, false
	err := Dispatch("retarget", []string{"id", "local"}, func(op Operation, v Verb) (uint64, error) {
		if v != Retarget {
			t.Fatalf("incorrect verb for revocation: %v", v)
		}
		switch op {
		case Edit:
			return 3, nil
		case Revoke:
			revoked = true
			return 0, denied
		case Publish, Report:
			published = true
		}
		return 1, nil
	})
	if !revoked || published || !errors.Is(err, denied) {
		t.Fatalf("revoked=%t published=%t err=%v", revoked, published, err)
	}
}
