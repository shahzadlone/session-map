package nativepresenter

import (
	"strings"
	"testing"
)

func TestLifetimeUsesExactKernelField(t *testing.T) {
	// comm may itself contain ')', spaces and digits that would otherwise
	// look like plausible field boundaries. Fields 3-21 precede starttime.
	const boot = "01234567-89ab-cdef-0123-456789abcdef"
	prefix := "19 (name) 123 4)) R" + strings.Repeat(" 0", 18) + " "
	const max = ^uint64(0)
	if v, ok := StartTime(boot, []byte(prefix+"18446744073709551615 123")); !ok || v != max {
		t.Fatalf("incorrect lifetime: %d, %v", v, ok)
	}
	for _, field := range []string{"", "-1", "18446744073709551616", "42a"} {
		if _, ok := StartTime(boot, []byte(prefix+field)); ok {
			t.Errorf("accepted unverifiable starttime %q", field)
		}
	}
}
