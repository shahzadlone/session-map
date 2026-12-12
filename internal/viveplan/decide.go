// Package viveplan provides a finite routing policy compiled from planner.vive.
// The host supplies observations and performs any separately authorized action.
package viveplan

//go:generate sh generate.sh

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
	OfferFresh // Availability only; never authorization to enroll.
	RequireRestore
	InspectContainer // Inspect the pinned runtime target; not permission to start it.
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

// ObserveBay reconciles runtime evidence and an opening decision for a
// registered project. Unknown or contradictory reports never authorize a route.
func ObserveBay(runtime, decision int) int {
	if uint(runtime) >= uint(len(observations)) || uint(decision) >= uint(len(observations[0])) {
		return StateUnverified
	}
	return int(observations[runtime][decision])
}

// Decide evaluates the checked Vive policy without loading a native library.
// An out-of-domain kind cannot run anything. Unknown evidence is not proof
// of absence; local and container decisions do not depend on Bay evidence.
func Decide(kind, state int, approved bool) int {
	if uint(kind) >= uint(len(decisions)) {
		return Refuse
	}
	if uint(state) >= uint(len(decisions[0])) {
		state = StateUnknown
	}
	a := 0
	if approved {
		a = 1
	}
	return int(decisions[kind][state][a])
}
