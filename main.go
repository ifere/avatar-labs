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
	"github.com/ifere/avatar-labs/config/responses"
	avatardelivery "github.com/ifere/avatar-labs/pkg/avatars/delivery/http"
	avatarusecase "github.com/ifere/avatar-labs/pkg/avatars/usecases"
	callusecase "github.com/ifere/avatar-labs/pkg/calls/usecases"
	enginedelivery "github.com/ifere/avatar-labs/pkg/engines/delivery/http"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	cfg := config.Load()

	avatars, err := InitializeAvatars(cfg)
	if err != nil {
		log.Error("could not load the avatars", "error", err)
		os.Exit(1)
	}
	engines := InitializeEngines(cfg)
	calls, callDelivery := InitializeCalls(cfg, engines, avatars, log)
	go rehearse(context.Background(), avatars, log)

	router := mux.NewRouter()
	router.HandleFunc("/health", health(calls, avatars)).Methods(http.MethodGet)
	avatardelivery.NewAvatarDelivery(avatars, cfg.Agent).Start(router)
	enginedelivery.NewEngineDelivery(engines).Start(router)
	callDelivery.Start(router)
	router.PathPrefix("/").Handler(http.FileServer(http.Dir(cfg.WebDir))).Methods(http.MethodGet)

	log.Info("avatar labs is listening", "addr", cfg.Addr, "engines", engines.Names(), "faces", avatars.Names())
	if err := http.ListenAndServe(cfg.Addr, router); err != nil {
		log.Error("stopped", "error", err)
		os.Exit(1)
	}
}

func health(calls *callusecase.CallUseCase, avatars *avatarusecase.AvatarUseCase) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		responses.JSON(w, http.StatusOK, map[string]any{"ok": true, "live_calls": calls.LiveCount(), "faces": avatars.Names()})
	}
}

// rehearse keeps the pool's records fresh between calls: a provider never tried, one let back
// in after a rest, or one not seen for two minutes is asked for an avatar with nobody watching.
func rehearse(ctx context.Context, avatars *avatarusecase.AvatarUseCase, log *slog.Logger) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		for _, provider := range avatars.Due(2 * time.Minute) {
			if err := avatars.Rehearse(ctx, provider, 5*time.Second); err != nil {
				log.Info("rehearsal failed", "provider", provider, "error", err)
			}
		}
	}
}
