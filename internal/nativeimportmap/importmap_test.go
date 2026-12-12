package nativeimportmap

import (
	"bytes"
	"testing"
)

func TestImportCapacityCountsOnlyNewIdentities(t *testing.T) {
	// A full library may still review/apply an exact match that already has
	// local authority. The same Bay ID is not a conflict with its own row.
	existing := Shareable | Present | Identical | BayOccupied | PrivateAuthority
	facts := []byte{existing, Shareable, existing}
	count, err := Classify(9999, facts)
	if err != nil || count != 1 || !bytes.Equal(facts, []byte{0, 1, 0}) {
		t.Fatalf("valid merge at limit: %v, %d, %v", facts, count, err)
	}
	if _, err := Classify(9999, []byte{Shareable, existing, Shareable}); err == nil {
		t.Fatal("offered oversized merged library")
	}
}

func TestDoNotReplayConsumedReviewAsNoop(t *testing.T) {
	if publish, err := Publish(true, false, 0); publish || err == nil {
		t.Fatal("accepted unreviewed base because its rows were already present")
	}
	if publish, err := Publish(true, true, 0); publish || err != nil {
		t.Fatal("all-exact reviewed batch must not replace the map", err)
	}
}
