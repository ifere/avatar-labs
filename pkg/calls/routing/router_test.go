package routing

import (
	"testing"
	"time"
)

type clock struct{ at time.Time }

func (c *clock) now() time.Time       { return c.at }
func (c *clock) pass(d time.Duration) { c.at = c.at.Add(d) }
func routerAt() (*Router, *clock)     { c := &clock{at: time.Unix(1000, 0)}; return NewRouter(c.now), c }

func TestWithNoFaceTheVoiceGoesToThePage(t *testing.T) {
	s, _ := routerAt()
	if got := s.Route(1); got != ToPage {
		t.Fatalf("voice went to the %v", got)
	}
	if _, seen, why := s.Seen(); seen || why != "no face" {
		t.Fatalf("seen=%v why=%q", seen, why)
	}
}

func TestAFaceIsNotSeenUntilItsVideoArrives(t *testing.T) {
	s, _ := routerAt()
	s.SetAvatar("ada", true)
	if _, seen, why := s.Seen(); seen || why != "connecting" {
		t.Fatalf("a face with no video yet: seen=%v why=%q", seen, why)
	}
	if got := s.Route(1); got != ToPage {
		t.Fatalf("it is not alive, so the voice must not wait on it; went to the %v", got)
	}
	if !s.Alive() {
		t.Fatal("coming alive changes what is seen")
	}
	if s.Alive() {
		t.Fatal("already alive: nothing changes")
	}
	if face, seen, _ := s.Seen(); !seen || face != "ada" {
		t.Fatalf("face=%q seen=%v", face, seen)
	}
}

func TestAFaceThatCarriesSoundSpeaksTheReplyItWasAliveFor(t *testing.T) {
	s, _ := routerAt()
	s.SetAvatar("ada", true)
	s.Alive()
	if got := s.Route(1); got != ToAvatar {
		t.Fatalf("voice went to the %v", got)
	}
}

func TestAFaceThatOnlyMovesLeavesTheVoiceOnThePage(t *testing.T) {
	s, _ := routerAt()
	s.SetAvatar("loop", false)
	s.Alive()
	if got := s.Route(1); got != ToPage {
		t.Fatalf("voice went to the %v", got)
	}
	if s.Stalled("video stalled") != nil {
		t.Fatal("it was not voicing the reply, so there is nothing to hand back")
	}
}

func TestAStallMidReplyHandsTheRestToThePageFromWhereTheFaceGot(t *testing.T) {
	s, c := routerAt()
	s.SetAvatar("ada", true)
	s.Alive()
	s.Route(7)
	c.pass(1300 * time.Millisecond)
	handover := s.Stalled("video stalled")
	if handover == nil || handover.Reply != 7 || handover.From != 1300*time.Millisecond {
		t.Fatalf("handover = %+v", handover)
	}
	if got := s.Route(7); got != ToPage {
		t.Fatalf("the rest of the reply went to the %v", got)
	}
	if _, seen, why := s.Seen(); seen || why != "video stalled" {
		t.Fatalf("seen=%v why=%q", seen, why)
	}
}

func TestTheVoiceReturnsToAFaceOnlyAtTheStartOfAReply(t *testing.T) {
	s, _ := routerAt()
	s.SetAvatar("ada", true)
	s.Alive()
	s.Route(7)
	s.Stalled("video stalled")
	s.Alive() // the video is back while reply 7 is still being said
	if got := s.Route(7); got != ToPage {
		t.Fatalf("mid-reply the voice moved back to the %v", got)
	}
	s.Ended(7)
	if got := s.Route(8); got != ToAvatar {
		t.Fatalf("the next reply went to the %v", got)
	}
}

func TestTakingTheFaceOffMidReplyHandsTheRestBackToo(t *testing.T) {
	s, c := routerAt()
	s.SetAvatar("ada", true)
	s.Alive()
	s.Route(3)
	c.pass(400 * time.Millisecond)
	if handover := s.RemoveAvatar(); handover == nil || handover.From != 400*time.Millisecond {
		t.Fatalf("handover = %+v", handover)
	}
	if s.Avatar() != "" {
		t.Fatal("the face is still on")
	}
}

func TestChangingFaceBetweenRepliesStartsUnseen(t *testing.T) {
	s, _ := routerAt()
	s.SetAvatar("ada", true)
	s.Alive()
	s.SetAvatar("sol", true)
	if _, seen, _ := s.Seen(); seen {
		t.Fatal("the new face has sent no video yet")
	}
	if got := s.Route(1); got != ToPage {
		t.Fatalf("voice went to the %v", got)
	}
}
