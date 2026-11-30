// Command avatar-labs is the Avatar Labs gateway: it stands between a page and a voice engine
// and gives the agent an avatar it can put on, change and lose without the call noticing.
// Settings are LABS_* environment variables (see config).
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/gorilla/mux"

	"github.com/ifere/avatar-labs/config"
	avatardelivery "github.com/ifere/avatar-labs/pkg/avatars/delivery/http"
	enginedelivery "github.com/ifere/avatar-labs/pkg/engines/delivery/http"
	healthdelivery "github.com/ifere/avatar-labs/pkg/health/delivery/http"
	projectdelivery "github.com/ifere/avatar-labs/pkg/projects/delivery/http"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	cfg := config.Load()

	avatars, err := InitializeAvatars(cfg)
	if err != nil {
		log.Error("could not load the avatars", "error", err)
		os.Exit(1)
	}
	projects, err := InitializeProjects(cfg)
	if err != nil {
		log.Error("could not load the projects", "error", err)
		os.Exit(1)
	}
	engines := InitializeEngines(cfg)
	calls, callDelivery := InitializeCalls(engines, avatars, projects, log)
	go avatars.KeepRehearsed(context.Background(), 2*time.Minute, log)

	router := mux.NewRouter()
	healthdelivery.NewHealthDelivery(calls, avatars).Start(router)
	avatardelivery.NewAvatarDelivery(avatars, cfg.Agent).Start(router)
	enginedelivery.NewEngineDelivery(engines).Start(router)
	projectdelivery.NewProjectDelivery(projects).Start(router)
	callDelivery.Start(router)
	router.PathPrefix("/").Handler(http.FileServer(http.Dir(cfg.WebDir))).Methods(http.MethodGet, http.MethodHead)

	log.Info("avatar labs is listening", "addr", cfg.Addr, "engines", engines.Names(), "faces", avatars.Names())
	if err := http.ListenAndServe(cfg.Addr, router); err != nil {
		log.Error("stopped", "error", err)
		os.Exit(1)
	}
}
