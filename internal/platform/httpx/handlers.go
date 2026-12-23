package httpx

// Handlers combines the operations every REST contract declares (health and
// docs), so one value satisfies each surface's generated ServerInterface.
type Handlers struct {
	Health
	Docs
}
