// Package routing decides, moment by moment, where an agent's voice goes and whether its
// avatar is shown. The voice always works; an avatar is shown only while its video arrives, a
// reply's voice goes to one place (the avatar if it lip-syncs and is alive when the reply
// begins, otherwise the page), and if the avatar stalls mid-reply the rest is handed back to the
// page from where it got. The Router holds no sockets or timers, so every rule is a test.
package routing

import "time"

// Destination is where a reply's voice is sent.
type Destination int

const (
	ToPage   Destination = iota // straight to the listener: voice alone
	ToAvatar                    // to the avatar, which speaks it with its lips
)

func (s Destination) String() string {
	if s == ToAvatar {
		return "avatar"
	}
	return "page"
}

// Handback is the rest of a reply, given back to the page when its avatar stalled.
type Handback struct {
	Reply uint32
	From  time.Duration // how much of the reply the avatar had already spoken
}

// Router is one call's avatar and where its voice is going. Not safe for concurrent use: the
// session that owns it serialises what it is told.
type Router struct {
	now func() time.Time

	avatar  string // "" when the agent wears none
	carries bool   // the avatar speaks the voice itself
	alive   bool
	why     string // why it is not seen, for the page to say

	reply uint32 // the reply being voiced now, 0 between replies
	sink  Destination
	begun time.Time // when the avatar began this reply
}

// NewRouter makes a router with no avatar. now is the clock (nil for the real one).
func NewRouter(now func() time.Time) *Router {
	if now == nil {
		now = time.Now
	}
	return &Router{now: now, why: "no face"}
}

// SetAvatar puts an avatar on. It is not seen until it is Alive.
func (s *Router) SetAvatar(avatar string, carriesSound bool) {
	s.avatar, s.carries, s.alive, s.why = avatar, carriesSound, false, "connecting"
}

// RemoveAvatar takes the avatar off. A reply it was voicing is handed back, as for a stall.
func (s *Router) RemoveAvatar() *Handback {
	handover := s.Stalled("no face")
	s.avatar, s.carries = "", false
	return handover
}

// Alive says the avatar's video is arriving. It reports whether that changes what is seen.
func (s *Router) Alive() bool {
	if s.avatar == "" || s.alive {
		return false
	}
	s.alive, s.why = true, ""
	return true
}

// Stalled says the avatar's video has stopped, or the avatar has failed. If the avatar was in the
// middle of voicing a reply, the rest of it is returned for the page to say.
func (s *Router) Stalled(why string) *Handback {
	s.alive, s.why = false, why
	if s.reply == 0 || s.sink != ToAvatar {
		return nil
	}
	s.sink = ToPage
	return &Handback{Reply: s.reply, From: s.now().Sub(s.begun)}
}

// Route says where this reply's voice goes. The first sound of a reply decides, and the answer
// holds for the reply unless the avatar stalls under it.
func (s *Router) Route(reply uint32) Destination {
	if reply != s.reply {
		s.reply, s.begun = reply, s.now()
		s.sink = ToPage
		if s.alive && s.carries {
			s.sink = ToAvatar
		}
	}
	return s.sink
}

// Ended says a reply is over: heard to its end, or talked over.
func (s *Router) Ended(reply uint32) {
	if reply == s.reply {
		s.reply = 0
	}
}

// Seen is the avatar the listener should be looking at, if any, and otherwise why not.
func (s *Router) Seen() (avatar string, seen bool, why string) {
	return s.avatar, s.avatar != "" && s.alive, s.why
}

// Avatar is the avatar on, alive or not.
func (s *Router) Avatar() string { return s.avatar }
