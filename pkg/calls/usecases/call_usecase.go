// Package callusecase places calls on voice engines and keeps the live sessions.
package callusecase

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	apperrors "github.com/ifere/avatar-labs/config/errors"
	models "github.com/ifere/avatar-labs/models/calls"
	"github.com/ifere/avatar-labs/pkg/calls"
	"github.com/ifere/avatar-labs/pkg/calls/session"
	"github.com/ifere/avatar-labs/pkg/engines"
)

// CallUseCase places calls and keeps the live ones by ID.
type CallUseCase struct {
	engines engines.EngineUseCaseI
	avatars session.AvatarSource
	agent   string // the agent a page gets unless it names one
	log     *slog.Logger

	mu   sync.Mutex
	live map[string]*session.Session
}

// NewCallUseCase makes a CallUseCase.
func NewCallUseCase(engineUseCase engines.EngineUseCaseI, avatarSource session.AvatarSource, agent string, log *slog.Logger) *CallUseCase {
	return &CallUseCase{
		engines: engineUseCase, avatars: avatarSource, agent: agent, log: log,
		live: map[string]*session.Session{},
	}
}

// Run places a call on the engine and model asked for, then carries it until either end hangs up.
func (u *CallUseCase) Run(ctx context.Context, page session.Conn, start models.CallStart) error {
	engine, err := u.engines.Get(start.Engine)
	if err != nil {
		return apperrors.Refusal{Message: err.Error()}
	}
	if !u.engines.Allows(engine, start.Model) {
		return apperrors.Refusal{Message: fmt.Sprintf("The %s engine does not offer the model %q.", engine.Name(), start.Model)}
	}
	if start.Agent == "" {
		start.Agent = u.agent
	}
	connection, err := engine.Dial(ctx, engines.CallRequest{Agent: start.Agent, Model: start.Model})
	if err != nil {
		u.log.Warn("could not place the call", "engine", engine.Name(), "error", err)
		return apperrors.Refusal{Message: "The " + engine.Name() + " voice engine could not be reached."}
	}
	u.log.Info("call placed", "engine", engine.Name(), "model", start.Model, "agent", start.Agent)
	s, err := session.New(page, connection, u.avatars, u.log, func(s *session.Session) {
		u.mu.Lock()
		u.live[s.ID] = s
		u.mu.Unlock()
	})
	if err != nil {
		connection.Close()
		return apperrors.Dropped{Reason: err.Error()}
	}
	s.Run(context.Background())
	u.mu.Lock()
	delete(u.live, s.ID)
	u.mu.Unlock()
	u.log.Info("call ended", "call", s.ID)
	return nil
}

// Get is the live session with this ID, or nil.
func (u *CallUseCase) Get(id string) *session.Session {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.live[id]
}

// LiveCount is how many calls are in progress.
func (u *CallUseCase) LiveCount() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.live)
}

var _ calls.CallUseCaseI = (*CallUseCase)(nil)
