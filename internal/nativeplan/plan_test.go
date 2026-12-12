package nativeplan

import "testing"

// Public wire values of the compiled routing policy.
const (
	KindLocal = 1 + iota
	KindBay
	KindContainer
)
const (
	StateUnknown = iota
	StateRunning
	StateStopped
	StateMissingDisk
	StateRecipeOnly
	StateAbsent
	StateUnverified
)
const (
	Refuse = iota
	LaunchLocal
	AttachBay
	ResumeBay
	OfferFresh
	RequireRestore
	InspectContainer
)
const (
	RuntimeUnknown = iota
	RuntimeRunning
	RuntimeStopped
	RuntimeMissing
)
const (
	DecisionUnknown = iota
	DecisionAttach
	DecisionCold
	DecisionMissing
	DecisionBlocked
)

func TestObserveBay(t *testing.T) {
	verified := map[[2]int]int{
		{RuntimeRunning, DecisionAttach}:  StateRunning,
		{RuntimeStopped, DecisionCold}:    StateStopped,
		{RuntimeMissing, DecisionMissing}: StateMissingDisk,
	}
	for _, runtime := range []int{-1, RuntimeUnknown, RuntimeRunning, RuntimeStopped, RuntimeMissing, 257} {
		for _, decision := range []int{-1, DecisionUnknown, DecisionAttach, DecisionCold, DecisionMissing, DecisionBlocked, 257} {
			want, ok := verified[[2]int{runtime, decision}]
			if !ok {
				want = StateUnverified
			}
			got, admitted := ObserveBay(runtime, decision)
			if runtime < 0 || runtime > RuntimeMissing || decision < 0 || decision > DecisionBlocked {
				if admitted {
					t.Errorf("admitted out-of-domain observations: %d, %d", runtime, decision)
				}
				continue
			}
			if !admitted || got != want {
				t.Errorf("runtime %d, decision %d: got %d, want %d", runtime, decision, got, want)
			}
		}
	}
}

func TestDecide(t *testing.T) {
	for _, approved := range []bool{false, true} {
		for _, tc := range []struct{ state, want int }{
			{StateUnknown, Refuse}, {StateRunning, AttachBay}, {StateStopped, ResumeBay},
			{StateMissingDisk, RequireRestore}, {StateRecipeOnly, OfferFresh},
			{StateAbsent, Refuse}, {StateUnverified, Refuse}, {-1, Refuse}, {256, Refuse},
		} {
			got, admitted := Decide(KindBay, tc.state, approved)
			validState := tc.state >= StateUnknown && tc.state <= StateUnverified
			if admitted != validState || admitted && got != tc.want {
				t.Errorf("bay state %d, approved=%t: got %d, want %d", tc.state, approved, got, tc.want)
			}
			local, container := Refuse, Refuse
			if approved {
				local, container = LaunchLocal, InspectContainer
			}
			for _, route := range []struct{ kind, want int }{
				{KindLocal, local}, {KindContainer, container}, {0, Refuse}, {-1, Refuse}, {257, Refuse},
			} {
				got, admitted := Decide(route.kind, tc.state, approved)
				valid := validState && route.kind >= 0 && route.kind <= KindContainer
				if admitted != valid || admitted && got != route.want {
					t.Errorf("kind %d, state %d, approved=%t: got %d, want %d", route.kind, tc.state, approved, got, route.want)
				}
			}
		}
	}
}
