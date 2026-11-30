// Package avatars is the video avatars an agent can be seen as, and the providers that draw them.
//
// An avatar either only moves (the page plays the voice) or carries the sound itself, lip-syncing
// to the voice it is given. Each provider implements AvatarRepoI; nothing else in the gateway
// knows one provider from another.
package avatars

import (
	"context"
	"time"
)

// VideoSink receives an avatar's video: one encoded frame and how long it is shown for.
type VideoSink func(frame []byte, shown time.Duration) error

// AvatarStream is one avatar on one call.
type AvatarStream interface {
	Name() string
	// CarriesSound says whether the avatar speaks the voice it is given (Hear) itself. If not,
	// the page plays the voice and the avatar is only told when speech starts and stops.
	CarriesSound() bool
	// Show sends video to the sink until the context ends or the stream fails.
	Show(ctx context.Context, sink VideoSink) error
	// Speaking says the agent has started or stopped being heard.
	Speaking(on bool)
	// Hear gives the avatar a piece of a reply's voice (16-bit mono PCM) to speak.
	Hear(reply uint32, pcm []byte)
	// Hush stops whatever it is saying: the listener has talked over it.
	Hush()
}

// AvatarRepoI is a provider of an avatar: it opens a fresh stream for each call.
type AvatarRepoI interface {
	Name() string // the provider's name, e.g. "loop" or "did"
	NewStream() (AvatarStream, error)
}

// Optional capabilities a stream may have.
type (
	// Refresher can send a frame that stands alone when the viewer has lost the picture.
	Refresher interface{ Refresh() }
	// OutageSimulator can stop its video for a while, to show the fallback to voice.
	OutageSimulator interface{ SimulateOutage(d time.Duration) }
	// StallReporter is told when its video stopped while being watched.
	StallReporter interface{ ReportStall() }
	// ProviderNamer says which provider is drawing it now.
	ProviderNamer interface{ ProviderName() string }
)
