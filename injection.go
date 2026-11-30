package main

import (
	"log/slog"
	"time"

	"github.com/ifere/avatar-labs/config"
	avatarrepo "github.com/ifere/avatar-labs/pkg/avatars/repositories"
	avatarusecase "github.com/ifere/avatar-labs/pkg/avatars/usecases"
	calldelivery "github.com/ifere/avatar-labs/pkg/calls/delivery/http"
	callusecase "github.com/ifere/avatar-labs/pkg/calls/usecases"
	enginerepo "github.com/ifere/avatar-labs/pkg/engines/repositories"
	engineusecase "github.com/ifere/avatar-labs/pkg/engines/usecases"
)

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

// InitializeCalls wires calls to the engines and the avatar pool.
func InitializeCalls(cfg config.Config, engines *engineusecase.EngineUseCase, avatars *avatarusecase.AvatarUseCase, log *slog.Logger) (*callusecase.CallUseCase, calldelivery.CallDelivery) {
	calls := callusecase.NewCallUseCase(engines, avatars, cfg.Agent, log)
	return calls, calldelivery.NewCallDelivery(calls)
}
