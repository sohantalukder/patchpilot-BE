// Package storerelease holds the store release rules (ADR-0031) that
// customer-api and the worker share: stored credentials, the canonical
// production action an approval binds, status mapping and the store jobs.
// The store clients are internal/storeapi; persistence and authorization
// live in internal/domain/tenancy and internal/worker.
package storerelease

// Kinds of store connection, one per platform.
const (
	KindPlay     = "google_play"
	KindAppStore = "app_store_connect"
)

// KindFor is the store of a platform: Google Play for android, App Store Connect for ios.
func KindFor(platform string) string {
	if platform == "ios" {
		return KindAppStore
	}
	return KindPlay
}

// ProductionTrack is the Play track whose changes count as production.
const ProductionTrack = "production"

// iOS rows use these tracks: a TestFlight build, or an App Store version.
const (
	TrackTestFlight = "testflight"
	TrackAppStore   = "app_store"
)
