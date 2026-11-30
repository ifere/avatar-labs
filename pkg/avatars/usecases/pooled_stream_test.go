package avatarusecase

import (
	"context"
	"errors"
	"testing"
	"time"

	models "github.com/ifere/avatar-labs/models/providers"
	"github.com/ifere/avatar-labs/pkg/avatars"
)

// sitter is a face that shows a frame after `after`, or never (after < 0).
type sitter struct {
	after time.Duration
	err   error
}

func (s *sitter) Name() string        { return "ada" }
func (s *sitter) CarriesSound() bool  { return false }
func (s *sitter) Speaking(bool)       {}
func (s *sitter) Hear(uint32, []byte) {}
func (s *sitter) Hush()               {}
func (s *sitter) Show(ctx context.Context, sink avatars.VideoSink) error {
	if s.err != nil {
		return s.err
	}
	if s.after < 0 {
		<-ctx.Done()
		return nil
	}
	select {
	case <-ctx.Done():
		return nil
	case <-time.After(s.after):
	}
	sink([]byte{1}, 40*time.Millisecond)
	<-ctx.Done()
	return nil
}

func shows(t *testing.T, f avatars.AvatarStream, within time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), within)
	defer cancel()
	got := make(chan struct{}, 1)
	go f.Show(ctx, func([]byte, time.Duration) error {
		select {
		case got <- struct{}{}:
		default:
		}
		return nil
	})
	select {
	case <-got:
	case <-ctx.Done():
		t.Fatal("no frame reached the sink")
	}
}

func TestAProviderThatFailsAtOnceIsPassedOverForTheNext(t *testing.T) {
	p := NewAvatarUseCase(nil)
	p.Register("ada", testRepo{name: "broken", err: errors.New("401")})
	p.Register("ada", testRepo{name: "fine", stream: &sitter{after: 10 * time.Millisecond}})
	p.RecordShown("broken", 100*time.Millisecond, true) // ranked first
	worn, err := p.NewStream("ada")
	if err != nil {
		t.Fatal(err)
	}
	shows(t, worn, 2*time.Second)
	if got := worn.(*PooledStream).ProviderName(); got != "fine" {
		t.Fatalf("drawn by %s", got)
	}
	standings := map[string]models.ProviderStats{}
	for _, s := range p.Stats() {
		standings[s.Provider] = s
	}
	if standings["broken"].Failed != 1 || standings["fine"].Shown != 1 {
		t.Fatalf("records: %+v", standings)
	}
}

func TestAProviderThatShowsNothingWithinItsPatienceIsGivenUpOn(t *testing.T) {
	p := NewAvatarUseCase(nil)
	p.Register("ada", testRepo{name: "silent", stream: &sitter{after: -1}})
	p.Register("ada", testRepo{name: "fine", stream: &sitter{after: 10 * time.Millisecond}})
	for range 3 {
		p.RecordShown("silent", 100*time.Millisecond, true) // patience: 2 s
	}
	worn, _ := p.NewStream("ada")
	began := time.Now()
	shows(t, worn, 5*time.Second)
	if waited := time.Since(began); waited < 2*time.Second || waited > 4*time.Second {
		t.Fatalf("waited %v", waited)
	}
	if got := worn.(*PooledStream).ProviderName(); got != "fine" {
		t.Fatalf("drawn by %s", got)
	}
}

func TestAStallIsCountedAgainstTheProviderDrawingTheFace(t *testing.T) {
	p := NewAvatarUseCase(nil)
	p.Register("ada", testRepo{name: "only", stream: &sitter{after: 0}})
	worn, _ := p.NewStream("ada")
	worn.(*PooledStream).ReportStall()
	if s := p.Stats()[0]; s.RecentStalls != 1 {
		t.Fatalf("stalls = %d", s.RecentStalls)
	}
}
