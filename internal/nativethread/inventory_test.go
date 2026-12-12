package nativethread

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestMissingAcrossGrowthAndLateBlobArrival(t *testing.T) {
	var inv Inventory
	want := []string{}
	key := func(i int) string {
		// Force a split above an existing subtree, then within a long common prefix.
		return fmt.Sprintf("%x%s%03x", i%16, strings.Repeat("f", 60), i)
	}
	for i := 150; i >= 0; i-- {
		k := key(i)
		if i%3 == 0 {
			if err := inv.Packed(k); err != nil {
				t.Fatal(err)
			}
		}
		for range 2 {
			if _, err := inv.Scan([]byte("blob:sha256:" + k)); err != nil {
				t.Fatal(err)
			}
		}
		if i%3 == 1 {
			if err := inv.Packed(k); err != nil {
				t.Fatal(err)
			}
		} else if i%3 == 2 {
			want = append(want, k)
		}
	}
	slices.Sort(want)
	got, err := inv.Missing()
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v, err %v", got, want, err)
	}
}
