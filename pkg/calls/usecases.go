// Package calls is a conversation through the gateway: placing it on an engine, and the
// sessions that are live.
package calls

import (
	"context"

	models "github.com/ifere/avatar-labs/models/calls"
	"github.com/ifere/avatar-labs/pkg/calls/session"
)

// CallUseCaseI places calls and finds the live ones.
type CallUseCaseI interface {
	// Run places a call on the engine asked for and carries it until it ends. An error means
	// the call never began: errors.Refusal has words for the page, errors.Dropped has none.
	Run(ctx context.Context, page session.Conn, start models.CallStart) error
	// Get is the live session with this ID, or nil.
	Get(id string) *session.Session
	// LiveCount is how many calls are in progress.
	LiveCount() int
}
