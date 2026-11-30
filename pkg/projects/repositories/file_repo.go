// Package projectrepo keeps projects in a JSON file, with a default project from the environment.
package projectrepo

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"

	models "github.com/ifere/avatar-labs/models/projects"
)

// FileRepo is the projects listed in a JSON file (an array of projects). The default project is
// always there, so a gateway with no file still serves its demo page.
type FileRepo struct {
	projects map[string]models.Project
}

// NewFileRepo reads path (if it is not empty) and adds the default project unless the file has one
// with the same ID.
func NewFileRepo(path string, fallback models.Project) (*FileRepo, error) {
	repo := &FileRepo{projects: map[string]models.Project{fallback.ID: fallback}}
	if path == "" {
		return repo, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading the projects: %w", err)
	}
	var listed []models.Project
	if err := json.Unmarshal(data, &listed); err != nil {
		return nil, fmt.Errorf("reading the projects: %w", err)
	}
	for _, project := range listed {
		if project.ID == "" || project.Agent == "" {
			return nil, fmt.Errorf("a project needs an id and an agent: %+v", project)
		}
		repo.projects[project.ID] = project
	}
	return repo, nil
}

// Get is the project with this ID.
func (r *FileRepo) Get(id string) (models.Project, error) {
	project, ok := r.projects[id]
	if !ok {
		return models.Project{}, fmt.Errorf("there is no project %q", id)
	}
	return project, nil
}

// All are every project, by ID.
func (r *FileRepo) All() []models.Project {
	all := make([]models.Project, 0, len(r.projects))
	for _, project := range r.projects {
		all = append(all, project)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].ID < all[j].ID })
	return all
}
