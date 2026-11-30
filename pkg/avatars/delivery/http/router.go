// Package avatardelivery serves the avatars and the provider pool's records over HTTP.
package avatardelivery

import (
	"net/http"

	"github.com/gorilla/mux"

	"github.com/ifere/avatar-labs/config/responses"
	"github.com/ifere/avatar-labs/pkg/avatars"
)

// AvatarDelivery is the avatar endpoints.
type AvatarDelivery struct {
	avatarUseCase avatars.AvatarUseCaseI
	agent         string
}

// NewAvatarDelivery makes an AvatarDelivery. agent is the default agent, reported with the list.
func NewAvatarDelivery(avatarUseCase avatars.AvatarUseCaseI, agent string) AvatarDelivery {
	return AvatarDelivery{avatarUseCase: avatarUseCase, agent: agent}
}

// Start registers the routes.
func (a AvatarDelivery) Start(router *mux.Router) {
	router.HandleFunc("/v1/avatars", a.GetAvatars).Methods(http.MethodGet)
	router.HandleFunc("/v1/faces", a.GetAvatars).Methods(http.MethodGet) // the demo page's name for it
	router.HandleFunc("/v1/providers", a.GetProviders).Methods(http.MethodGet)
}

// GetAvatars lists the avatars that can be asked for.
func (a AvatarDelivery) GetAvatars(w http.ResponseWriter, _ *http.Request) {
	responses.JSON(w, http.StatusOK, map[string]any{"faces": a.avatarUseCase.Names(), "agent": a.agent})
}

// GetProviders is the pool's records: who draws which avatar, how fast, and who is resting.
func (a AvatarDelivery) GetProviders(w http.ResponseWriter, _ *http.Request) {
	responses.JSON(w, http.StatusOK, map[string]any{"providers": a.avatarUseCase.Stats()})
}
