// Package enginedelivery serves the voice engines over HTTP.
package enginedelivery

import (
	"net/http"

	"github.com/gorilla/mux"

	"github.com/ifere/avatar-labs/config/responses"
	"github.com/ifere/avatar-labs/pkg/engines"
)

// EngineDelivery is the engine endpoints.
type EngineDelivery struct {
	engineUseCase engines.EngineUseCaseI
}

// NewEngineDelivery makes an EngineDelivery.
func NewEngineDelivery(engineUseCase engines.EngineUseCaseI) EngineDelivery {
	return EngineDelivery{engineUseCase: engineUseCase}
}

// Start registers the routes.
func (e EngineDelivery) Start(router *mux.Router) {
	router.HandleFunc("/v1/engines", e.GetEngines).Methods(http.MethodGet)
}

// GetEngines lists the engines a call may choose, and the models each offers.
func (e EngineDelivery) GetEngines(w http.ResponseWriter, _ *http.Request) {
	offered := []map[string]any{}
	for _, name := range e.engineUseCase.Names() {
		engine, _ := e.engineUseCase.Get(name)
		offered = append(offered, map[string]any{"engine": name, "models": engine.Models()})
	}
	responses.JSON(w, http.StatusOK, map[string]any{"engines": offered})
}
