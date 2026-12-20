package types

// WorkEligibleOrder is the only view of an order that work management may hold: its ID and whether it is confirmed.
type WorkEligibleOrder struct {
	ID        string
	Confirmed bool
}
