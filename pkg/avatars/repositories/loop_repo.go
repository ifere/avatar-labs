package avatarrepo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4/pkg/media/ivfreader"

	"github.com/ifere/avatar-labs/pkg/avatars"
)

// LoopRepo is the lab's stand-in avatar provider: two short loops of video, one at rest and
// one talking, played from memory. It needs no key, so it is what switching is built and tested
// against. Its avatars only move: the page plays the voice.
type LoopRepo struct {
	avatar        string
	idle, talking clip
}

// Name is the provider's name.
func (r *LoopRepo) Name() string { return "loop" }

// Avatar is the avatar this repo draws.
func (r *LoopRepo) Avatar() string { return r.avatar }

// NewStream opens the avatar for one call.
func (r *LoopRepo) NewStream() (avatars.AvatarStream, error) {
	return &LoopStream{name: r.avatar, idle: r.idle, talking: r.talking}, nil
}

// LoopStream plays a LoopRepo's avatar on one call. Its video can be stopped for a while
// (SimulateOutage), to show what a call does when a provider's video goes.
type LoopStream struct {
	name          string
	idle, talking clip
	speaking      atomic.Bool
	restart       atomic.Bool // the viewer has lost the picture: begin the loop again

	mu        sync.Mutex
	unplugged time.Time // no video is sent until this moment
}

type clip struct {
	frames [][]byte
	shown  time.Duration // each frame
}

// LoadLoopRepos makes a LoopRepo for every folder under dir that holds an idle.ivf and a
// talking.ivf (VP8, each beginning with its only keyframe), named after the folder.
func LoadLoopRepos(dir string) ([]*LoopRepo, error) {
	folders, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var repos []*LoopRepo
	for _, folder := range folders {
		if !folder.IsDir() {
			continue
		}
		name := folder.Name()
		idle, err := readClip(filepath.Join(dir, name, "idle.ivf"))
		if err != nil {
			return nil, fmt.Errorf("avatar %s: %w", name, err)
		}
		talking, err := readClip(filepath.Join(dir, name, "talking.ivf"))
		if err != nil {
			return nil, fmt.Errorf("avatar %s: %w", name, err)
		}
		repos = append(repos, &LoopRepo{avatar: name, idle: idle, talking: talking})
	}
	return repos, nil
}

func readClip(path string) (clip, error) {
	file, err := os.Open(path)
	if err != nil {
		return clip{}, err
	}
	defer file.Close()
	reader, header, err := ivfreader.NewWith(file)
	if err != nil {
		return clip{}, err
	}
	c := clip{shown: time.Second * time.Duration(header.TimebaseNumerator) / time.Duration(header.TimebaseDenominator)}
	for {
		frame, _, err := reader.ParseNextFrame()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return clip{}, err
		}
		c.frames = append(c.frames, frame)
	}
	if len(c.frames) == 0 {
		return clip{}, fmt.Errorf("%s has no frames", path)
	}
	return c, nil
}

func (l *LoopStream) Name() string        { return l.name }
func (l *LoopStream) CarriesSound() bool  { return false }
func (l *LoopStream) Speaking(on bool)    { l.speaking.Store(on) }
func (l *LoopStream) Hear(uint32, []byte) {}
func (l *LoopStream) Hush()               { l.speaking.Store(false) }

// Refresh restarts the picture from a keyframe, for a viewer that has lost a frame.
func (l *LoopStream) Refresh() { l.restart.Store(true) }

// SimulateOutage stops the video for a while, as a provider's outage would.
func (l *LoopStream) SimulateOutage(d time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.unplugged = time.Now().Add(d)
}

func (l *LoopStream) plugged() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return time.Now().After(l.unplugged)
}

// Show plays whichever loop fits the moment, always entering a loop at its first frame (its
// only keyframe), so a viewer who joins or a change of mood starts the picture cleanly.
func (l *LoopStream) Show(ctx context.Context, sink avatars.VideoSink) error {
	current, at := &l.idle, 0
	tick := time.NewTicker(l.idle.shown)
	defer tick.Stop()
	wasPlugged := true
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		plugged := l.plugged()
		if !plugged {
			wasPlugged = false
			continue
		}
		want := &l.idle
		if l.speaking.Load() {
			want = &l.talking
		}
		if want != current || !wasPlugged || l.restart.Swap(false) {
			current, at, wasPlugged = want, 0, true
		}
		if err := sink(current.frames[at], current.shown); err != nil {
			return err
		}
		at = (at + 1) % len(current.frames)
	}
}
