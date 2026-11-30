// Package calldelivery serves calls over HTTP: the page's call socket and controls on a live call.
package calldelivery

import (
	"net/http"

	"github.com/gorilla/mux"
	"github.com/gorilla/websocket"

	"github.com/ifere/avatar-labs/pkg/calls"
)

// CallDelivery is the call endpoints.
type CallDelivery struct {
	callUseCase calls.CallUseCaseI
	upgrader    websocket.Upgrader
}

// NewCallDelivery makes a CallDelivery.
func NewCallDelivery(callUseCase calls.CallUseCaseI) CallDelivery {
	return CallDelivery{callUseCase: callUseCase}
}

// Start registers the routes.
func (c CallDelivery) Start(router *mux.Router) {
	router.HandleFunc("/v1/call", c.Call).Methods(http.MethodGet)
	router.HandleFunc("/v1/calls/{id}/screen", c.AcceptVideo).Methods(http.MethodPost)
	router.HandleFunc("/v1/calls/{id}/face", c.SetAvatar).Methods(http.MethodPost)
	router.HandleFunc("/v1/calls/{id}/avatar", c.SetAvatar).Methods(http.MethodPost)
	router.HandleFunc("/v1/calls/{id}/unplug", c.SimulateOutage).Methods(http.MethodPost)
}
