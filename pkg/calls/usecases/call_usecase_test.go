package callusecase

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	apperrors "github.com/ifere/avatar-labs/config/errors"
	"github.com/ifere/avatar-labs/mocks"
	callmodels "github.com/ifere/avatar-labs/models/calls"
	models "github.com/ifere/avatar-labs/models/projects"
	"github.com/ifere/avatar-labs/pkg/avatars"
	engineusecase "github.com/ifere/avatar-labs/pkg/engines/usecases"
	projectrepo "github.com/ifere/avatar-labs/pkg/projects/repositories"
	projectusecase "github.com/ifere/avatar-labs/pkg/projects/usecases"
)

type noAvatars struct{}

func (noAvatars) Names() []string             { return nil }
func (noAvatars) Resolve(heard string) string { return heard }
func (noAvatars) NewStream(string) (avatars.AvatarStream, error) {
	return nil, errors.New("no avatars here")
}

func setUp(t *testing.T, engine *mocks.Engine) *CallUseCase {
	t.Helper()
	repo, err := projectrepo.NewFileRepo("", models.Project{ID: "emma", Agent: "emma", Engine: "thibo"})
	if err != nil {
		t.Fatal(err)
	}
	engines := engineusecase.NewEngineUseCase()
	engines.Register(engine)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return NewCallUseCase(engines, noAvatars{}, projectusecase.NewProjectUseCase(repo, nil), "emma", log)
}

func TestACallForAProjectGoesToItsAgentWhateverThePageAsks(t *testing.T) {
	engine := &mocks.Engine{EngineName: "thibo", Line: mocks.NewLine()}
	u := setUp(t, engine)
	page := mocks.NewLine()
	done := make(chan error, 1)
	go func() {
		done <- u.Run(context.Background(), page, callmodels.CallStart{Project: "emma", Agent: "verity"})
	}()
	deadline := time.After(2 * time.Second)
	for len(engine.Requests()) == 0 {
		select {
		case <-deadline:
			t.Fatal("the engine was never dialled")
		case <-time.After(10 * time.Millisecond):
		}
	}
	if got := engine.Requests()[0].Agent; got != "emma" {
		t.Fatalf("a keyless project reached the agent %q", got)
	}
	page.Close()
	engine.Line.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if u.LiveCount() != 0 {
		t.Fatal("an ended call is still counted as live")
	}
}

func TestAnEngineThatCannotBeReachedIsRefusedInWordsForThePage(t *testing.T) {
	u := setUp(t, &mocks.Engine{EngineName: "thibo", Fails: true})
	err := u.Run(context.Background(), mocks.NewLine(), callmodels.CallStart{})
	var refusal apperrors.Refusal
	if !errors.As(err, &refusal) || refusal.Message == "" {
		t.Fatalf("expected a refusal with words, got %v", err)
	}
}

func TestActingOnACallThatIsNotLiveIsNotFound(t *testing.T) {
	u := setUp(t, &mocks.Engine{EngineName: "thibo", Line: mocks.NewLine()})
	var notFound apperrors.NotFound
	if err := u.SetAvatar("nope", "sol"); !errors.As(err, &notFound) {
		t.Fatalf("got %v", err)
	}
	if _, err := u.AcceptVideo("nope", ""); !errors.As(err, &notFound) {
		t.Fatalf("got %v", err)
	}
	if err := u.SimulateOutage("nope", time.Second); !errors.As(err, &notFound) {
		t.Fatalf("got %v", err)
	}
}

func TestThePagesFirstMessageReachesTheEngineWithTheProjectsAgentAndWithoutItsKey(t *testing.T) {
	page := mocks.NewLine()
	page.Say(`{"type":"start","agent":"verity","key":"secret","start":{"project":"emma","key":"secret"}}`)
	_, data, err := pin(page, "emma").ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if !strings.Contains(got, `"agent":"emma"`) || strings.Contains(got, "secret") {
		t.Fatalf("the engine would see %s", got)
	}
}
