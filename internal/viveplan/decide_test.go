package viveplan

import "testing"

func TestDecide(t *testing.T) {
	for _, approved := range []bool{false, true} {
		for _, tc := range []struct{ state, want int }{
			{StateUnknown, Refuse}, {StateRunning, AttachBay}, {StateStopped, ResumeBay},
			{StateMissingDisk, RequireRestore}, {StateRecipeOnly, OfferFresh},
			{StateAbsent, Refuse}, {StateUnverified, Refuse}, {-1, Refuse}, {256, Refuse},
		} {
			if got := Decide(KindBay, tc.state, approved); got != tc.want {
				t.Errorf("bay state %d, approved=%t: got %d, want %d", tc.state, approved, got, tc.want)
			}
			local, container := Refuse, Refuse
			if approved {
				local, container = LaunchLocal, InspectContainer
			}
			for _, route := range []struct{ kind, want int }{
				{KindLocal, local}, {KindContainer, container}, {0, Refuse}, {-1, Refuse}, {257, Refuse},
			} {
				if got := Decide(route.kind, tc.state, approved); got != route.want {
					t.Errorf("kind %d, state %d, approved=%t: got %d, want %d", route.kind, tc.state, approved, got, route.want)
				}
			}
		}
	}
}
