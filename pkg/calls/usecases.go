// Package calls is a conversation through the gateway: placing it on an engine for a project,
// and controlling the live ones.
package calls

import (
	"context"
	"time"

	models "github.com/ifere/avatar-labs/models/calls"
	"github.com/ifere/avatar-labs/pkg/calls/session"
)

// CallUseCaseI places calls and acts on live ones by ID. Errors are config/errors types:
// Refusal (words for the page), Dropped, NotFound, Conflict.
type CallUseCaseI interface {
	// Run places a call and carries it until it ends. An error means it never began.
	Run(ctx context.Context, page session.Conn, start models.CallStart) error
	// SetAvatar puts an avatar on a live call ("none" takes it off).
	SetAvatar(id, avatar string) error
	// AcceptVideo answers the page's WebRTC offer for the call's video and returns the answer.
	AcceptVideo(id, offer string) (string, error)
	// SimulateOutage stops the call's avatar video for a while, to show the fallback to voice.
	SimulateOutage(id string, d time.Duration) error
	// LiveCount is how many calls are in progress.
	LiveCount() int
}
