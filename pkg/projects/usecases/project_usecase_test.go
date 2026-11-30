package projectusecase

import (
	"errors"
	"testing"
	"time"

	apperrors "github.com/ifere/avatar-labs/config/errors"
	models "github.com/ifere/avatar-labs/models/projects"
	projectrepo "github.com/ifere/avatar-labs/pkg/projects/repositories"
)

func emma() models.Project {
	return models.Project{
		ID: "emma", Agent: "emma", Keys: []string{HashKey("emma-key")},
		Origins: []string{"http://localhost:5180"},
		Quotas:  models.Quotas{MaxConcurrent: 1, DailyMinutes: 1},
	}
}

func useCase(t *testing.T, now func() time.Time) *ProjectUseCase {
	t.Helper()
	repo, err := projectrepo.NewFileRepo("", emma())
	if err != nil {
		t.Fatal(err)
	}
	return NewProjectUseCase(repo, now)
}

func refused(err error) bool {
	var refusal apperrors.Refusal
	return errors.As(err, &refusal)
}

func TestACallNeedsTheProjectsKeyAndAnAllowedPage(t *testing.T) {
	u := useCase(t, nil)
	if _, err := u.Authorize("emma", "emma-key", "http://localhost:5180/"); err != nil {
		t.Fatalf("the right key from the right page was refused: %v", err)
	}
	if _, err := u.Authorize("emma", "wrong", "http://localhost:5180"); !refused(err) {
		t.Fatalf("a wrong key got through: %v", err)
	}
	if _, err := u.Authorize("emma", "emma-key", "https://evil.example"); !refused(err) {
		t.Fatalf("another site's page got through: %v", err)
	}
	if _, err := u.Authorize("nobody", "", ""); !refused(err) {
		t.Fatalf("an unknown project got through: %v", err)
	}
}

func TestAProjectIsHeldToItsCallsAtOnceAndItsMinutesADay(t *testing.T) {
	day := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	u := useCase(t, func() time.Time { return day })
	release, err := u.Admit(emma())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := u.Admit(emma()); !refused(err) {
		t.Fatal("a second call at once was let in past a cap of one")
	}
	release(2 * time.Minute) // the call ran two minutes: over the day's one
	if _, err := u.Admit(emma()); !refused(err) {
		t.Fatal("a call was let in after the day's minutes were used")
	}
	day = day.Add(24 * time.Hour)
	if _, err := u.Admit(emma()); err != nil {
		t.Fatalf("a new day did not bring new minutes: %v", err)
	}
}
