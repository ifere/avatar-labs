// Package projects is the apps that run calls through the gateway: who they are, which agent and
// engine their calls use, and what they may spend.
package projects

import models "github.com/ifere/avatar-labs/models/projects"

// ProjectRepoI is where projects are kept.
type ProjectRepoI interface {
	// Get is the project with this ID.
	Get(id string) (models.Project, error)
	// All are every project, by ID.
	All() []models.Project
}
