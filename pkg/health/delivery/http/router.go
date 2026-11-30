// Package healthdelivery answers whether the gateway is up, and how busy it is.
package healthdelivery

import (
	"net/http"

	"github.com/gorilla/mux"

	"github.com/ifere/avatar-labs/config/responses"
	"github.com/ifere/avatar-labs/pkg/avatars"
	"github.com/ifere/avatar-labs/pkg/calls"
)

// HealthDelivery is the health endpoint.
type HealthDelivery struct {
	calls   calls.CallUseCaseI
	avatars avatars.AvatarUseCaseI
}

// NewHealthDelivery makes a HealthDelivery.
func NewHealthDelivery(callUseCase calls.CallUseCaseI, avatarUseCase avatars.AvatarUseCaseI) HealthDelivery {
	return HealthDelivery{calls: callUseCase, avatars: avatarUseCase}
}

// Start registers the route.
func (h HealthDelivery) Start(router *mux.Router) {
	router.HandleFunc("/health", h.GetHealth).Methods(http.MethodGet)
}

// GetHealth reports the live calls and the avatars on offer.
func (h HealthDelivery) GetHealth(w http.ResponseWriter, _ *http.Request) {
	responses.JSON(w, http.StatusOK, map[string]any{"ok": true, "live_calls": h.calls.LiveCount(), "faces": h.avatars.Names()})
}
