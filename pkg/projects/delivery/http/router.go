// Package projectdelivery serves a project's public settings to its page.
package projectdelivery

import (
	"net/http"

	"github.com/gorilla/mux"

	"github.com/ifere/avatar-labs/config/responses"
	"github.com/ifere/avatar-labs/pkg/projects"
)

// ProjectDelivery is the project endpoints.
type ProjectDelivery struct {
	projectUseCase projects.ProjectUseCaseI
}

// NewProjectDelivery makes a ProjectDelivery.
func NewProjectDelivery(projectUseCase projects.ProjectUseCaseI) ProjectDelivery {
	return ProjectDelivery{projectUseCase: projectUseCase}
}

// Start registers the routes.
func (p ProjectDelivery) Start(router *mux.Router) {
	router.HandleFunc("/v1/projects/{id}", p.GetProject).Methods(http.MethodGet)
}

// GetProject is what a page may know about its project: name, agent, branding, nothing secret.
func (p ProjectDelivery) GetProject(w http.ResponseWriter, r *http.Request) {
	project, err := p.projectUseCase.Get(mux.Vars(r)["id"])
	if err != nil {
		responses.Error(w, http.StatusNotFound, "no such project")
		return
	}
	responses.JSON(w, http.StatusOK, project.Public())
}
