package avatarusecase

import (
	"context"
	"errors"
	"testing"
	"time"

	models "github.com/ifere/avatar-labs/models/providers"
	"github.com/ifere/avatar-labs/pkg/avatars"
)

type clock struct{ at time.Time }

func (c *clock) now() time.Time       { return c.at }
func (c *clock) pass(d time.Duration) { c.at = c.at.Add(d) }

// testRepo is a provider with a name, opening the stream it was given.
type testRepo struct {
	name   string
	stream avatars.AvatarStream
	err    error
}

func (r testRepo) Name() string { return r.name }
func (r testRepo) NewStream() (avatars.AvatarStream, error) {
	if r.err != nil {
		return nil, r.err
	}
	return r.stream, nil
}

func three() (*AvatarUseCase, *clock) {
	c := &clock{at: time.Unix(1000, 0)}
	p := NewAvatarUseCase(c.now)
	for _, name := range []string{"near", "far", "flaky"} {
		p.Register("ada", testRepo{name: name})
	}
	return p, c
}

func order(t *testing.T, p *AvatarUseCase) []string {
	t.Helper()
	candidates, err := p.Candidates("ada")
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, c := range candidates {
		names = append(names, c.Provider)
	}
	return names
}

func same(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestTheProviderThatShowsAFaceSoonestIsChosenFirst(t *testing.T) {
	p, _ := three()
	p.RecordShown("far", 1800*time.Millisecond, false)
	p.RecordShown("near", 300*time.Millisecond, false)
	p.RecordShown("flaky", 700*time.Millisecond, false)
	if got := order(t, p); !same(got, []string{"near", "flaky", "far"}) {
		t.Fatalf("order = %v", got)
	}
}

func TestAProviderNothingIsKnownAboutIsNotAssumedToBeFast(t *testing.T) {
	p, _ := three()
	p.RecordShown("near", 300*time.Millisecond, false)
	p.RecordShown("far", 1800*time.Millisecond, false)
	if got := order(t, p); !same(got, []string{"near", "flaky", "far"}) {
		t.Fatalf("order = %v: an untried provider is ranked at %v", got, Untried)
	}
}

func TestStallsCountAgainstAProviderForAWhile(t *testing.T) {
	p, c := three()
	p.RecordShown("near", 300*time.Millisecond, false)
	p.RecordShown("flaky", 500*time.Millisecond, false)
	p.RecordShown("far", 1800*time.Millisecond, false)
	p.RecordStall("near")
	if got := order(t, p); !same(got, []string{"flaky", "near", "far"}) {
		t.Fatalf("order = %v: a provider whose video just stopped should not be first", got)
	}
	c.pass(stallsForget + time.Second)
	if got := order(t, p); got[0] != "near" {
		t.Fatalf("order = %v: the stall should have been forgotten", got)
	}
}

func TestAProviderThatFailsTwiceRunningIsRestedAndThenTriedAgain(t *testing.T) {
	p, c := three()
	p.RecordShown("near", 300*time.Millisecond, false)
	p.RecordFailure("near", "no video in time")
	if got := order(t, p); got[0] != "near" {
		t.Fatalf("one failure is not a reason to rest it: %v", got)
	}
	p.RecordFailure("near", "no video in time")
	if got := order(t, p); !same(got, []string{"far", "flaky"}) {
		t.Fatalf("order = %v: a resting provider must not be chosen", got)
	}
	c.pass(restFor + time.Second)
	if got := p.Due(time.Hour); !same(got, []string{"far", "flaky", "near"}) {
		t.Fatalf("due = %v: rested, it is due a rehearsal before a caller is sent to it", got)
	}
	p.RecordShown("near", 300*time.Millisecond, true)
	if got := order(t, p); got[0] != "near" {
		t.Fatalf("order = %v: it passed its rehearsal and should be chosen again", got)
	}
}

func TestWhenEveryProviderIsRestingTheyAreAllStillOffered(t *testing.T) {
	p, _ := three()
	for _, name := range []string{"near", "far", "flaky"} {
		p.RecordFailure(name, "down")
		p.RecordFailure(name, "down")
	}
	if got := order(t, p); len(got) != 3 {
		t.Fatalf("order = %v: a doubtful face is better than a certain none", got)
	}
}

func TestItWaitsTwiceAProvidersUsualTimeBeforeTryingAnother(t *testing.T) {
	p, _ := three()
	if got := p.Patience("near"); got != 2*Untried {
		t.Fatalf("patience with an untried provider = %v", got)
	}
	for range 10 {
		p.RecordShown("far", 1800*time.Millisecond, false)
	}
	if got := p.Patience("far"); got != 3600*time.Millisecond {
		t.Fatalf("patience = %v", got)
	}
	p.RecordShown("near", 200*time.Millisecond, false)
	if got := p.Patience("near"); got != 2*time.Second {
		t.Fatalf("patience = %v: never less than two seconds", got)
	}
}

// still is a face that shows a frame after a delay, or fails.
type still struct {
	after time.Duration
	fails bool
}

func (s still) Name() string        { return "still" }
func (s still) CarriesSound() bool  { return false }
func (s still) Speaking(bool)       {}
func (s still) Hear(uint32, []byte) {}
func (s still) Hush()               {}
func (s still) Show(ctx context.Context, sink avatars.VideoSink) error {
	select {
	case <-ctx.Done():
		return nil
	case <-time.After(s.after):
	}
	if s.fails {
		return errors.New("the provider said no")
	}
	return sink([]byte{0}, 40*time.Millisecond)
}

func TestARehearsalTimesAProviderWithNobodyWatching(t *testing.T) {
	p := NewAvatarUseCase(nil)
	p.Register("ada", testRepo{name: "quick", stream: still{after: 30 * time.Millisecond}})
	p.Register("ada", testRepo{name: "slow", stream: still{after: 400 * time.Millisecond}})
	p.Register("ada", testRepo{name: "broken", stream: still{after: 10 * time.Millisecond, fails: true}})

	if got := p.Due(time.Hour); len(got) != 3 {
		t.Fatalf("due = %v: nothing has been tried yet", got)
	}
	for _, name := range []string{"quick", "slow"} {
		if err := p.Rehearse(context.Background(), name, time.Second); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if err := p.Rehearse(context.Background(), "slow", 100*time.Millisecond); err == nil {
		t.Fatal("a rehearsal that ran out of time should count as a failure")
	}
	for range 2 {
		if err := p.Rehearse(context.Background(), "broken", time.Second); err == nil {
			t.Fatal("a provider that gives an error has failed its rehearsal")
		}
	}
	candidates, _ := p.Candidates("ada")
	if len(candidates) != 2 || candidates[0].Provider != "quick" || candidates[1].Provider != "slow" {
		t.Fatalf("candidates = %+v", candidates)
	}
	standings := p.Stats()
	if last := standings[len(standings)-1]; last.Provider != "broken" || last.State != models.Resting || last.LastError == "" {
		t.Fatalf("standings = %+v", standings)
	}
}

func TestANameAsItWasHeardFindsTheAvatarThatWasMeant(t *testing.T) {
	p := NewAvatarUseCase(nil)
	p.Register("ada", testRepo{name: "loop"})
	p.Register("sol", testRepo{name: "loop"})
	for heard, want := range map[string]string{"Sol": "sol", "Solar": "sol", " ADA ": "ada", "none": "none", "bob": "bob", "s": "s"} {
		if got := p.Resolve(heard); got != want {
			t.Errorf("%q was taken for %q, not %q", heard, got, want)
		}
	}
}
