// Package viveplan provides the Vive routing policy for observed target state.
// The host supplies observations and performs any separately authorized action.
package viveplan

import "github.com/shahzadlone/session-map/internal/nativeplan"

//go:generate sh ../../tools/vive-native.sh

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
	state, ok := nativeplan.ObserveBay(runtime, decision)
	if !ok {
		return StateUnverified
	}
	return state
}

// Decide calls the linked native policy. The export rejects invalid domain values.
// An out-of-domain kind cannot run anything. Unknown evidence is not proof
// of absence; local and container decisions do not depend on Bay evidence.
func Decide(kind, state int, approved bool) int {
	if uint(state) > StateUnverified {
		state = StateUnknown
	}
	action, ok := nativeplan.Decide(kind, state, approved)
	if !ok {
		return Refuse
	}
	return action
}
