// Package avatarusecase chooses which provider draws an avatar, the way a load balancer picks
// a server: it records each provider's time to first frame, stalls and failures, sends the next
// request to the one expected to answer soonest, rests one that keeps failing, and rehearses
// providers (asks for an avatar with nobody watching) to keep the records fresh.
package avatarusecase

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	models "github.com/ifere/avatar-labs/models/providers"
	"github.com/ifere/avatar-labs/pkg/avatars"
)

const (
	remembered   = 20                      // how many of a provider's last times to face are kept
	restAfter    = 2                       // failures in a row before a provider is rested
	restFor      = 20 * time.Second        // how long it rests before it may be tried again
	stallCost    = 500 * time.Millisecond  // what each recent stall adds to a provider's expected wait
	stallsForget = 60 * time.Second        // a stall this old no longer counts against it
	Untried      = 1500 * time.Millisecond // the wait assumed of a provider nothing is known about
)

// Candidate is one provider that could draw an avatar, and how long it is expected to take.
type Candidate struct {
	Provider string
	Repo     avatars.AvatarRepoI
	Expected time.Duration
}

type provider struct {
	name      string
	times     []time.Duration // time to face, most recent last
	stalls    []time.Time
	failures  int // in a row
	failed    int // ever
	shown     int // times it has shown a face, calls and rehearsals both
	restUntil time.Time
	lastError string
	rehearsed time.Time
	used      time.Time
}

// AvatarUseCase is the providers and the avatars each offers.
type AvatarUseCase struct {
	mu        sync.Mutex
	now       func() time.Time
	providers map[string]*provider
	offers    map[string][]Candidate // face -> who offers it
}

// NewAvatarUseCase makes an empty pool. now is the clock (nil for the real one).
func NewAvatarUseCase(now func() time.Time) *AvatarUseCase {
	if now == nil {
		now = time.Now
	}
	return &AvatarUseCase{now: now, providers: map[string]*provider{}, offers: map[string][]Candidate{}}
}

// Register says a provider can draw an avatar.
func (p *AvatarUseCase) Register(avatar string, repo avatars.AvatarRepoI) {
	p.mu.Lock()
	defer p.mu.Unlock()
	name := repo.Name()
	if p.providers[name] == nil {
		p.providers[name] = &provider{name: name}
	}
	p.offers[avatar] = append(p.offers[avatar], Candidate{Provider: name, Repo: repo})
}

// Names are the avatars that can be asked for.
func (p *AvatarUseCase) Names() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	names := make([]string, 0, len(p.offers))
	for name := range p.offers {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Resolve is the avatar probably meant by a name as it was heard: the same but for capitals,
// or one that begins the other ("Solar" for sol). A name like none is returned as it came.
func (p *AvatarUseCase) Resolve(heard string) string {
	heard = strings.ToLower(strings.TrimSpace(heard))
	for _, name := range p.Names() {
		if strings.HasPrefix(heard, name) || (len(heard) >= 3 && strings.HasPrefix(name, heard)) {
			return name
		}
	}
	return heard
}

// Candidates are the providers that could draw this avatar, soonest expected first. Resting
// providers are left out unless all are resting: a doubtful avatar beats a certain none.
func (p *AvatarUseCase) Candidates(avatar string) ([]Candidate, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	offers := p.offers[avatar]
	if len(offers) == 0 {
		return nil, fmt.Errorf("there is no face called %q", avatar)
	}
	var fit, resting []Candidate
	for _, offer := range offers {
		who := p.providers[offer.Provider]
		offer.Expected = p.expected(who)
		if p.state(who) == models.Resting {
			resting = append(resting, offer)
		} else {
			fit = append(fit, offer)
		}
	}
	if len(fit) == 0 {
		fit = resting
	}
	sort.SliceStable(fit, func(i, j int) bool { return fit[i].Expected < fit[j].Expected })
	return fit, nil
}

// expected is how long this provider would probably take to show a face now: the middle of its
// recent times, and more for each time its video has lately stopped.
func (p *AvatarUseCase) expected(who *provider) time.Duration {
	wait := Untried
	if len(who.times) > 0 {
		wait = percentile(who.times, 50)
	}
	return wait + time.Duration(p.recentStalls(who))*stallCost
}

func (p *AvatarUseCase) recentStalls(who *provider) int {
	since, count := p.now().Add(-stallsForget), 0
	for _, at := range who.stalls {
		if at.After(since) {
			count++
		}
	}
	return count
}

func (p *AvatarUseCase) state(who *provider) models.ProviderState {
	switch {
	case who.failures >= restAfter && p.now().Before(who.restUntil):
		return models.Resting
	case who.failures >= restAfter:
		return models.Trying
	case who.shown == 0 && who.failed == 0:
		return models.Untested
	default:
		return models.Healthy
	}
}

// Patience is how long to wait for this provider's first frame before trying another: twice
// what it usually takes, and never less than two seconds.
func (p *AvatarUseCase) Patience(providerName string) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	who := p.providers[providerName]
	if who == nil || len(who.times) == 0 {
		return 2 * Untried
	}
	return max(2*percentile(who.times, 95), 2*time.Second)
}

// RecordShown records that a provider showed a face, and how long that took.
func (p *AvatarUseCase) RecordShown(providerName string, took time.Duration, rehearsal bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	who := p.providers[providerName]
	if who == nil {
		return
	}
	who.times = append(who.times, took)
	if len(who.times) > remembered {
		who.times = who.times[1:]
	}
	who.shown++
	who.failures, who.lastError = 0, ""
	if rehearsal {
		who.rehearsed = p.now()
	} else {
		who.used = p.now()
	}
}

// RecordFailure records that a provider did not show a face. Twice running and it is rested.
func (p *AvatarUseCase) RecordFailure(providerName, why string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	who := p.providers[providerName]
	if who == nil {
		return
	}
	who.failures++
	who.failed++
	who.lastError = why
	if who.failures >= restAfter {
		who.restUntil = p.now().Add(restFor)
	}
}

// RecordStall records that a provider's video stopped while it was being watched.
func (p *AvatarUseCase) RecordStall(providerName string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if who := p.providers[providerName]; who != nil {
		who.stalls = append(who.stalls, p.now())
		if len(who.stalls) > remembered {
			who.stalls = who.stalls[1:]
		}
	}
}

// Rehearse asks a provider for an avatar with nobody watching, and records how it did.
func (p *AvatarUseCase) Rehearse(ctx context.Context, providerName string, budget time.Duration) error {
	repo := p.anyRepo(providerName)
	if repo == nil {
		return fmt.Errorf("no provider called %q", providerName)
	}
	began := p.now()
	stream, err := repo.NewStream()
	if err != nil {
		p.RecordFailure(providerName, err.Error())
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	first := make(chan time.Duration, 1)
	err = stream.Show(ctx, func([]byte, time.Duration) error {
		select {
		case first <- p.now().Sub(began):
			cancel() // one frame is the whole of a rehearsal
		default:
		}
		return nil
	})
	select {
	case took := <-first:
		p.RecordShown(providerName, took, true)
		return nil
	default:
	}
	if err == nil {
		err = errors.New("no video in time")
	}
	p.RecordFailure(providerName, err.Error())
	return err
}

func (p *AvatarUseCase) anyRepo(providerName string) avatars.AvatarRepoI {
	p.mu.Lock()
	defer p.mu.Unlock()
	names := make([]string, 0, len(p.offers))
	for name := range p.offers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		for _, offer := range p.offers[name] {
			if offer.Provider == providerName {
				return offer.Repo
			}
		}
	}
	return nil
}

// Due are the providers that should be rehearsed now: never tried, rested and waiting to be
// let back in, or not seen for longer than `every`.
func (p *AvatarUseCase) Due(every time.Duration) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var due []string
	for name, who := range p.providers {
		last := who.rehearsed
		if who.used.After(last) {
			last = who.used
		}
		state := p.state(who)
		if state == models.Untested || state == models.Trying || (state == models.Healthy && p.now().Sub(last) >= every) {
			due = append(due, name)
		}
	}
	sort.Strings(due)
	return due
}

// Stats are every provider's record, soonest expected first.
func (p *AvatarUseCase) Stats() []models.ProviderStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	standings := make([]models.ProviderStats, 0, len(p.providers))
	for name, who := range p.providers {
		s := models.ProviderStats{
			Provider: name, State: p.state(who), ExpectedMs: p.expected(who).Milliseconds(),
			Samples: len(who.times), Shown: who.shown, Failed: who.failed,
			RecentStalls: p.recentStalls(who), LastError: who.lastError,
		}
		if len(who.times) > 0 {
			s.TimeToFaceP50 = percentile(who.times, 50).Milliseconds()
			s.TimeToFaceP95 = percentile(who.times, 95).Milliseconds()
		}
		if s.State == models.Resting {
			s.RestsForS = who.restUntil.Sub(p.now()).Seconds()
		}
		for faceName, offers := range p.offers {
			for _, offer := range offers {
				if offer.Provider == name {
					s.Faces = append(s.Faces, faceName)
				}
			}
		}
		sort.Strings(s.Faces)
		standings = append(standings, s)
	}
	sort.Slice(standings, func(i, j int) bool {
		if (standings[i].State == models.Resting) != (standings[j].State == models.Resting) {
			return standings[j].State == models.Resting
		}
		return standings[i].ExpectedMs < standings[j].ExpectedMs
	})
	return standings
}

func percentile(times []time.Duration, p int) time.Duration {
	sorted := append([]time.Duration(nil), times...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	return sorted[min(len(sorted)-1, len(sorted)*p/100)]
}

var _ avatars.AvatarUseCaseI = (*AvatarUseCase)(nil)

// KeepRehearsed keeps the pool's records fresh between calls: every five seconds, a provider never
// tried, one let back in after a rest, or one not seen for `every` is asked for an avatar with
// nobody watching.
func (u *AvatarUseCase) KeepRehearsed(ctx context.Context, every time.Duration, log *slog.Logger) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		for _, provider := range u.Due(every) {
			if err := u.Rehearse(ctx, provider, 5*time.Second); err != nil {
				log.Info("rehearsal failed", "provider", provider, "error", err)
			}
		}
	}
}
