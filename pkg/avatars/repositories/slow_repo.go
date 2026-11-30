package avatarrepo

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/ifere/avatar-labs/pkg/avatars"
)

// SlowRepo decorates another provider to be slow to start, and on every FailEvery-th stream
// never to start at all. It is the lab's second provider, so the pool can be seen choosing
// between two before a real one is signed up.
type SlowRepo struct {
	Inner     avatars.AvatarRepoI
	Delay     time.Duration
	FailEvery int
	made      atomic.Int64
}

// Name is the inner provider's name with "-slow" after it.
func (r *SlowRepo) Name() string { return r.Inner.Name() + "-slow" }

// NewStream opens the inner provider's stream, slowed.
func (r *SlowRepo) NewStream() (avatars.AvatarStream, error) {
	inner, err := r.Inner.NewStream()
	if err != nil {
		return nil, err
	}
	dead := r.FailEvery > 0 && r.made.Add(1)%int64(r.FailEvery) == 0
	return &slowStream{AvatarStream: inner, delay: r.Delay, dead: dead}, nil
}

type slowStream struct {
	avatars.AvatarStream
	delay time.Duration
	dead  bool
}

func (s *slowStream) Show(ctx context.Context, sink avatars.VideoSink) error {
	if s.dead {
		<-ctx.Done()
		return errors.New("the provider never sent video")
	}
	select {
	case <-ctx.Done():
		return nil
	case <-time.After(s.delay):
	}
	return s.AvatarStream.Show(ctx, sink)
}

// SimulateOutage and Refresh reach the stream inside.
func (s *slowStream) SimulateOutage(d time.Duration) {
	if f, ok := s.AvatarStream.(avatars.OutageSimulator); ok {
		f.SimulateOutage(d)
	}
}

func (s *slowStream) Refresh() {
	if f, ok := s.AvatarStream.(avatars.Refresher); ok {
		f.Refresh()
	}
}
