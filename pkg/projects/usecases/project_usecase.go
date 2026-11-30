// Package projectusecase authorises calls for projects and keeps their quotas.
package projectusecase

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strings"
	"sync"
	"time"

	apperrors "github.com/ifere/avatar-labs/config/errors"
	models "github.com/ifere/avatar-labs/models/projects"
	"github.com/ifere/avatar-labs/pkg/projects"
)

// ProjectUseCase authorises calls and counts each project's calls and minutes.
type ProjectUseCase struct {
	repo projects.ProjectRepoI
	now  func() time.Time

	mu      sync.Mutex
	live    map[string]int
	day     string
	minutes map[string]float64
}

// NewProjectUseCase makes a ProjectUseCase. now may be nil.
func NewProjectUseCase(repo projects.ProjectRepoI, now func() time.Time) *ProjectUseCase {
	if now == nil {
		now = time.Now
	}
	return &ProjectUseCase{repo: repo, now: now, live: map[string]int{}, minutes: map[string]float64{}}
}

// Get is the project with this ID.
func (u *ProjectUseCase) Get(id string) (models.Project, error) { return u.repo.Get(id) }

// Authorize is the project a call is for, if its key and the page's origin are allowed.
func (u *ProjectUseCase) Authorize(id, key, origin string) (models.Project, error) {
	project, err := u.repo.Get(id)
	if err != nil {
		return models.Project{}, apperrors.Refusal{Message: "This app is not set up for calls."}
	}
	if len(project.Keys) > 0 && !keyMatches(project.Keys, key) {
		return models.Project{}, apperrors.Refusal{Message: "This app's key was not accepted."}
	}
	if len(project.Origins) > 0 && origin != "" && !contains(project.Origins, strings.TrimRight(origin, "/")) {
		return models.Project{}, apperrors.Refusal{Message: "Calls for this app cannot start from this page."}
	}
	return project, nil
}

// Admit takes a call slot for the project, refusing it when the project is at its limits.
func (u *ProjectUseCase) Admit(project models.Project) (func(time.Duration), error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.roll()
	if cap := project.Quotas.MaxConcurrent; cap > 0 && u.live[project.ID] >= cap {
		return nil, apperrors.Refusal{Message: "Every line is busy. Try again in a moment."}
	}
	if cap := project.Quotas.DailyMinutes; cap > 0 && u.minutes[project.ID] >= cap {
		return nil, apperrors.Refusal{Message: "Today's call minutes are used up."}
	}
	u.live[project.ID]++
	var once sync.Once
	return func(ran time.Duration) {
		once.Do(func() {
			u.mu.Lock()
			defer u.mu.Unlock()
			u.roll()
			u.live[project.ID]--
			u.minutes[project.ID] += ran.Minutes()
		})
	}, nil
}

func (u *ProjectUseCase) roll() {
	if today := u.now().Format("2006-01-02"); today != u.day {
		u.day, u.minutes = today, map[string]float64{}
	}
}

// HashKey is how a project's key is kept in its file: SHA-256, hex.
func HashKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

func keyMatches(hashes []string, key string) bool {
	if key == "" {
		return false
	}
	given := HashKey(key)
	for _, hash := range hashes {
		if subtle.ConstantTimeCompare([]byte(hash), []byte(given)) == 1 {
			return true
		}
	}
	return false
}

func contains(list []string, item string) bool {
	for _, x := range list {
		if strings.TrimRight(x, "/") == item {
			return true
		}
	}
	return false
}

var _ projects.ProjectUseCaseI = (*ProjectUseCase)(nil)
