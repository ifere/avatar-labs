package avatarusecase

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/ifere/avatar-labs/pkg/avatars"
)

// NewStream gives a call the avatar it asked for, from the provider expected to show it
// soonest. The PooledStream fails over to the next provider if the chosen one shows nothing in
// time, and records every outcome. Only providers that handle sound like the first are tried
// after it, since the call has already routed the voice for that kind of avatar.
func (p *AvatarUseCase) NewStream(avatar string) (avatars.AvatarStream, error) {
	candidates, err := p.Candidates(avatar)
	if err != nil {
		return nil, err
	}
	w := &PooledStream{pool: p, name: avatar, queue: candidates}
	if err := w.next(); err != nil {
		return nil, err
	}
	return w, nil
}

// PooledStream is an avatar from the pool: one provider's stream at a time, and the providers
// still to try.
type PooledStream struct {
	pool  *AvatarUseCase
	name  string
	sound bool // whether the first provider's face carries sound; later ones must match

	mu       sync.Mutex
	queue    []Candidate
	provider string
	current  avatars.AvatarStream
	began    time.Time // when the current provider was asked
	shown    bool      // the current provider has shown a frame
	tried    []string
}

// next opens the next provider in the queue; one that cannot open a stream is recorded as failed.
func (w *PooledStream) next() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	first := w.current == nil && len(w.tried) == 0
	for len(w.queue) > 0 {
		candidate := w.queue[0]
		w.queue = w.queue[1:]
		if candidate.Repo == nil {
			continue
		}
		made, err := candidate.Repo.NewStream()
		w.tried = append(w.tried, candidate.Provider)
		if err != nil {
			w.pool.RecordFailure(candidate.Provider, err.Error())
			continue
		}
		if first {
			w.sound, first = made.CarriesSound(), false
		} else if made.CarriesSound() != w.sound {
			continue
		}
		w.provider, w.current, w.began, w.shown = candidate.Provider, made, w.pool.now(), false
		return nil
	}
	w.current = nil
	return fmt.Errorf("no provider could show the face %s (tried %v)", w.name, w.tried)
}

func (w *PooledStream) stream() avatars.AvatarStream {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.current
}

// ProviderName is who is drawing the avatar now.
func (w *PooledStream) ProviderName() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.provider
}

func (w *PooledStream) Name() string       { return w.name }
func (w *PooledStream) CarriesSound() bool { return w.sound }

func (w *PooledStream) Speaking(on bool) {
	if f := w.stream(); f != nil {
		f.Speaking(on)
	}
}

func (w *PooledStream) Hear(reply uint32, pcm []byte) {
	if f := w.stream(); f != nil {
		f.Hear(reply, pcm)
	}
}

func (w *PooledStream) Hush() {
	if f := w.stream(); f != nil {
		f.Hush()
	}
}

// Refresh and SimulateOutage are passed to the provider's stream, if it has them.
func (w *PooledStream) Refresh() {
	if f, ok := w.stream().(avatars.Refresher); ok {
		f.Refresh()
	}
}

func (w *PooledStream) SimulateOutage(d time.Duration) {
	if f, ok := w.stream().(avatars.OutageSimulator); ok {
		f.SimulateOutage(d)
	}
}

// ReportStall counts a stall (video stopped while watched) against the provider showing it.
func (w *PooledStream) ReportStall() {
	if provider := w.ProviderName(); provider != "" {
		w.pool.RecordStall(provider)
	}
}

var errNoFrame = errors.New("no video in time")

// letGo is how long a provider that is being given up on has to stop its face.
const letGo = time.Second

// Show runs the current provider's stream. Until its first frame it is on trial: no frame
// within its patience, or an error, and the next provider is tried. After that, errors are the
// call's to handle, as with any stream.
func (w *PooledStream) Show(ctx context.Context, sink avatars.VideoSink) error {
	for {
		w.mu.Lock()
		current, provider, began := w.current, w.provider, w.began
		w.mu.Unlock()
		if current == nil {
			return fmt.Errorf("no provider could show the face %s", w.name)
		}

		trial, cancel := context.WithCancel(ctx)
		first := make(chan struct{})
		var once sync.Once
		done := make(chan error, 1)
		go func() {
			done <- current.Show(trial, func(frame []byte, shown time.Duration) error {
				once.Do(func() {
					w.pool.RecordShown(provider, w.pool.now().Sub(began), false)
					w.mu.Lock()
					w.shown = true
					w.mu.Unlock()
					close(first)
				})
				return sink(frame, shown)
			})
		}()

		patience := time.NewTimer(w.pool.Patience(provider))
		var err error
		ended := false
		select {
		case <-first:
			patience.Stop()
			err = <-done // the face is the call's now
			cancel()
			return err
		case err = <-done:
			ended = true
		case <-patience.C:
			err = errNoFrame
		case <-ctx.Done():
		}
		patience.Stop()
		cancel()
		if !ended {
			select { // let the provider's face stop before another is asked
			case <-done:
			case <-time.After(letGo):
			}
		}
		if ctx.Err() != nil {
			return nil
		}
		select {
		case <-first: // a frame arrived as the trial ended: it was shown, so it was no failure
			return err
		default:
		}
		if err == nil {
			err = errNoFrame
		}
		w.pool.RecordFailure(provider, err.Error())
		if next := w.next(); next != nil {
			return next
		}
	}
}
