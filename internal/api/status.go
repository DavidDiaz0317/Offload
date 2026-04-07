package api

const (
	StateQueued    = "queued"
	StateCreating  = "creating"
	StateBuilding  = "building"
	StateRunning   = "running"
	StateSucceeded = "succeeded"
	StateFailed    = "failed"
)

var terminalStateSet = map[string]struct{}{
	StateSucceeded: {},
	StateFailed:    {},
}

// IsTerminalState returns true when no additional transitions are expected.
func IsTerminalState(state string) bool {
	_, ok := terminalStateSet[state]
	return ok
}
