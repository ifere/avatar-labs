// Package providers holds the models for avatar providers and how they are doing.
package providers

// ProviderState is how a provider stands in the pool.
type ProviderState string

const (
	Untested ProviderState = "untested" // never used and never rehearsed
	Healthy  ProviderState = "healthy"
	Resting  ProviderState = "resting" // failed repeatedly: not chosen until it has rested
	Trying   ProviderState = "trying"  // rested: the next request or rehearsal decides
)

// ProviderStats is one provider's record, as served at /v1/providers.
type ProviderStats struct {
	Provider      string        `json:"provider"`
	State         ProviderState `json:"state"`
	ExpectedMs    int64         `json:"expected_ms"` // what it is ranked by
	TimeToFaceP50 int64         `json:"time_to_face_p50_ms"`
	TimeToFaceP95 int64         `json:"time_to_face_p95_ms"`
	Samples       int           `json:"samples"`
	Shown         int           `json:"shown"`
	Failed        int           `json:"failed"`
	RecentStalls  int           `json:"recent_stalls"`
	LastError     string        `json:"last_error,omitempty"`
	RestsForS     float64       `json:"rests_for_s,omitempty"`
	Faces         []string      `json:"faces"`
}
