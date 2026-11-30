package projects

import (
	"time"

	models "github.com/ifere/avatar-labs/models/projects"
)

// ProjectUseCaseI decides whether a call may start for a project, and keeps its quotas.
type ProjectUseCaseI interface {
	// Authorize is the project a call is for, if the key and the page's origin are allowed.
	Authorize(id, key, origin string) (models.Project, error)
	// Admit takes one call slot. It returns release, to be called with how long the call ran.
	Admit(project models.Project) (release func(ran time.Duration), err error)
	// Get is the project with this ID.
	Get(id string) (models.Project, error)
}
