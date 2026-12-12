package nativeedit

import (
	"slices"
	"testing"
)

func TestIgnoredFolderFactsNeedNoSafeName(t *testing.T) {
	// An invalid byte in a hidden directory, an existing sibling or an
	// ordinary file must not abort a preview of otherwise admissible entries.
	rows := []byte{Directory | DotPrefix, Directory | SafeName, Directory | Sibling, 0, Directory | SafeName}
	bad, err := SelectFolders(rows)
	if err != nil || bad != -1 || !slices.Equal(rows, []byte{0, 1, 0, 0, 1}) {
		t.Fatalf("selected %v, unsafe index %d, error %v", rows, bad, err)
	}
}

func TestUnsafeCandidateRejectsBatch(t *testing.T) {
	rows := []byte{Directory | SafeName, Directory | DotPrefix, Directory, Directory}
	bad, err := SelectFolders(rows)
	if err != nil || bad != 2 {
		t.Fatalf("first unsafe index %d, error %v", bad, err)
	}
}
