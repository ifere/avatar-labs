// Package callusecase places calls on voice engines and keeps the live sessions.
package callusecase

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	apperrors "github.com/ifere/avatar-labs/config/errors"
	models "github.com/ifere/avatar-labs/models/calls"
	"github.com/ifere/avatar-labs/pkg/calls"
	"github.com/ifere/avatar-labs/pkg/calls/session"
	"github.com/ifere/avatar-labs/pkg/engines"
	"github.com/ifere/avatar-labs/pkg/projects"
)

// CallUseCase places calls and keeps the live ones by ID.
type CallUseCase struct {
	engines  engines.EngineUseCaseI
	avatars  session.AvatarSource
	projects projects.ProjectUseCaseI
	fallback string // the project a call is for when it names none
	log      *slog.Logger

	mu   sync.Mutex
	live map[string]*session.Session
}

// NewCallUseCase makes a CallUseCase.
func NewCallUseCase(engineUseCase engines.EngineUseCaseI, avatarSource session.AvatarSource, projectUseCase projects.ProjectUseCaseI, fallbackProject string, log *slog.Logger) *CallUseCase {
	return &CallUseCase{
		engines: engineUseCase, avatars: avatarSource, projects: projectUseCase,
		fallback: fallbackProject, log: log, live: map[string]*session.Session{},
	}
}

// Run places a call for its project, on the engine and model asked for (or the project's own),
// then carries it until either end hangs up.
func (u *CallUseCase) Run(ctx context.Context, page session.Conn, start models.CallStart) error {
	if start.Project == "" {
		start.Project = u.fallback
	}
	project, err := u.projects.Authorize(start.Project, start.Key, start.Origin)
	if err != nil {
		return err
	}
	if start.Agent == "" || start.Agent != project.Agent && len(project.Keys) == 0 {
		start.Agent = project.Agent // a project without a key cannot be used to reach other agents
	}
	if start.Engine == "" {
		start.Engine = project.Engine
	}
	if start.Model == "" {
		start.Model = project.Model
	}
	engine, err := u.engines.Get(start.Engine)
	if err != nil {
		return apperrors.Refusal{Message: err.Error()}
	}
	if !u.engines.Allows(engine, start.Model) {
		return apperrors.Refusal{Message: fmt.Sprintf("The %s engine does not offer the model %q.", engine.Name(), start.Model)}
	}
	release, err := u.projects.Admit(project)
	if err != nil {
		return err
	}
	began := time.Now()
	defer func() { release(time.Since(began)) }()
	connection, err := engine.Dial(ctx, engines.CallRequest{Agent: start.Agent, Model: start.Model})
	if err != nil {
		u.log.Warn("could not place the call", "engine", engine.Name(), "error", err)
		return apperrors.Refusal{Message: "The " + engine.Name() + " voice engine could not be reached."}
	}
	u.log.Info("call placed", "project", project.ID, "engine", engine.Name(), "model", start.Model, "agent", start.Agent)
	s, err := session.New(pin(page, start.Agent), connection, u.avatars, u.log, func(s *session.Session) {
		u.mu.Lock()
		u.live[s.ID] = s
		u.mu.Unlock()
		if project.Avatar != "" {
			if err := s.SetAvatar(project.Avatar); err != nil {
				u.log.Warn("the project's avatar could not be put on", "avatar", project.Avatar, "error", err)
			}
		}
	})
	if err != nil {
		connection.Close()
		return apperrors.Dropped{Reason: err.Error()}
	}
	s.Run(context.Background()) // the call outlives nothing but its own two ends
	u.mu.Lock()
	delete(u.live, s.ID)
	u.mu.Unlock()
	u.log.Info("call ended", "call", s.ID)
	return nil
}

func (u *CallUseCase) get(id string) (*session.Session, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if s := u.live[id]; s != nil {
		return s, nil
	}
	return nil, apperrors.NotFound{What: "call"}
}

// SetAvatar puts an avatar on a live call ("none" takes it off).
func (u *CallUseCase) SetAvatar(id, avatar string) error {
	s, err := u.get(id)
	if err != nil {
		return err
	}
	return s.SetAvatar(avatar)
}

// AcceptVideo answers the page's WebRTC offer for the call's video.
func (u *CallUseCase) AcceptVideo(id, offer string) (string, error) {
	s, err := u.get(id)
	if err != nil {
		return "", err
	}
	return s.AcceptVideo(offer)
}

// SimulateOutage stops the call's avatar video for a while.
func (u *CallUseCase) SimulateOutage(id string, d time.Duration) error {
	s, err := u.get(id)
	if err != nil {
		return err
	}
	if !s.SimulateOutage(d) {
		return apperrors.Conflict{Message: "no face is on that can be unplugged"}
	}
	return nil
}

// LiveCount is how many calls are in progress.
func (u *CallUseCase) LiveCount() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.live)
}

var _ calls.CallUseCaseI = (*CallUseCase)(nil)
