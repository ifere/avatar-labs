package main

import (
	"log/slog"
	"time"

	"github.com/ifere/avatar-labs/config"
	models "github.com/ifere/avatar-labs/models/projects"
	avatarrepo "github.com/ifere/avatar-labs/pkg/avatars/repositories"
	avatarusecase "github.com/ifere/avatar-labs/pkg/avatars/usecases"
	calldelivery "github.com/ifere/avatar-labs/pkg/calls/delivery/http"
	callusecase "github.com/ifere/avatar-labs/pkg/calls/usecases"
	enginerepo "github.com/ifere/avatar-labs/pkg/engines/repositories"
	engineusecase "github.com/ifere/avatar-labs/pkg/engines/usecases"
	projectrepo "github.com/ifere/avatar-labs/pkg/projects/repositories"
	projectusecase "github.com/ifere/avatar-labs/pkg/projects/usecases"
)

// DefaultProject is the project a call is for when it names none: the demo page's.
const DefaultProject = "default"

// InitializeAvatars loads the loop avatars and registers their providers with the pool.
func InitializeAvatars(cfg config.Config) (*avatarusecase.AvatarUseCase, error) {
	repos, err := avatarrepo.LoadLoopRepos(cfg.AvatarsDir)
	if err != nil {
		return nil, err
	}
	pool := avatarusecase.NewAvatarUseCase(nil)
	for _, repo := range repos {
		pool.Register(repo.Avatar(), repo)
		if cfg.Bench {
			pool.Register(repo.Avatar(), &avatarrepo.SlowRepo{Inner: repo, Delay: 900 * time.Millisecond, FailEvery: 4})
		}
	}
	return pool, nil
}

// InitializeEngines registers Thibo, and ElevenLabs when it has a key.
func InitializeEngines(cfg config.Config) *engineusecase.EngineUseCase {
	engines := engineusecase.NewEngineUseCase()
	engines.Register(&enginerepo.ThiboRepo{URL: cfg.ThiboURL, Key: cfg.ThiboKey, Offers: cfg.ThiboModels})
	if cfg.ElevenLabsKey != "" {
		engines.Register(&enginerepo.ElevenLabsRepo{
			Key:    cfg.ElevenLabsKey,
			Agents: map[string]string{cfg.Agent: cfg.ElevenLabsAgent},
			Offers: cfg.ElevenLabsModels,
		})
	}
	return engines
}

// InitializeProjects reads the projects file, with the default project from the settings.
func InitializeProjects(cfg config.Config) (*projectusecase.ProjectUseCase, error) {
	fallback := models.Project{
		ID: DefaultProject, Name: "Avatar Labs demo", Agent: cfg.Agent,
		Branding: models.Branding{DisplayName: "Avatar Labs"},
	}
	repo, err := projectrepo.NewFileRepo(cfg.Projects, fallback)
	if err != nil {
		return nil, err
	}
	return projectusecase.NewProjectUseCase(repo, nil), nil
}

// InitializeCalls wires calls to the engines, the avatar pool and the projects.
func InitializeCalls(engines *engineusecase.EngineUseCase, avatars *avatarusecase.AvatarUseCase, projects *projectusecase.ProjectUseCase, log *slog.Logger) (*callusecase.CallUseCase, calldelivery.CallDelivery) {
	calls := callusecase.NewCallUseCase(engines, avatars, projects, DefaultProject, log)
	return calls, calldelivery.NewCallDelivery(calls)
}
