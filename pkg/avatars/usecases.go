package avatars

import (
	"context"
	"log/slog"
	"time"

	models "github.com/ifere/avatar-labs/models/providers"
)

// AvatarUseCaseI is what the rest of the gateway asks of the avatar pool.
type AvatarUseCaseI interface {
	// Names are the avatars that can be asked for.
	Names() []string
	// Resolve turns a name as it was heard ("Solar") into the avatar meant ("sol").
	Resolve(heard string) string
	// NewStream opens an avatar for one call, from the best provider for it.
	NewStream(avatar string) (AvatarStream, error)
	// Stats are every provider's record.
	Stats() []models.ProviderStats
	// Due are the providers that should be rehearsed now.
	Due(every time.Duration) []string
	// Rehearse opens a provider's avatar with nobody watching, to time it.
	Rehearse(ctx context.Context, provider string, budget time.Duration) error
	// KeepRehearsed rehearses whichever providers are due, until the context ends.
	KeepRehearsed(ctx context.Context, every time.Duration, log *slog.Logger)
}
