// Package session is one conversation passing through the gateway: page on one side, voice
// engine on the other. It passes the engine's protocol straight through and adds the avatar:
// the set_face tool (answered here, never seen by the page), the avatar's video over WebRTC with
// a watch on it, and routing of each reply's voice to the avatar or the page (package routing),
// handing a reply back to the page when its avatar stalls. The voice never waits on the avatar.
package session

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"

	"github.com/ifere/avatar-labs/pkg/avatars"
	"github.com/ifere/avatar-labs/pkg/calls/routing"
)

const (
	VoiceRate = 24000 // the engine's voice: 16-bit mono at this many samples a second

	stalledAfter = 400 * time.Millisecond // no video for this long, and the avatar is not there
	steadyFor    = 600 * time.Millisecond // video for this long, and it is back
	watchEvery   = 100 * time.Millisecond
	reportEvery  = 100 * time.Millisecond // how often the engine is told how much an avatar has said
	handoverPart = VoiceRate * 2 * 4 / 10 // the rest of a reply goes to the page in 0.4 s pieces

	NoAvatar      = "none"     // the set_face value for voice only
	SetAvatarTool = "set_face" // the tool's name on the wire
	textFrame     = 1
	soundFrame    = 2
)

// Conn is one end of the call: the page's socket or the engine's.
type Conn interface {
	ReadMessage() (kind int, data []byte, err error)
	WriteMessage(kind int, data []byte) error
	Close() error
}

// conn serialises writes: several parts of a call speak to each end.
type conn struct {
	Conn
	mu sync.Mutex
}

func (w *conn) send(kind int, data []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.WriteMessage(kind, data)
}

func (w *conn) say(message map[string]any) error {
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}
	return w.send(textFrame, data)
}

// voiced is a reply whose voice went to the avatar: kept in case it stalls and the page has to
// finish it.
type voiced struct {
	pcm   []byte
	ended bool          // the engine has sent all of it
	stop  chan struct{} // closed when the avatar stops being the one saying it
}

// AvatarSource is where a session gets its avatars (the avatar pool).
type AvatarSource interface {
	Names() []string
	Resolve(heard string) string
	NewStream(name string) (avatars.AvatarStream, error)
}

// Session is one conversation.
type Session struct {
	ID      string
	page    *conn
	engine  *conn
	avatars AvatarSource
	log     *slog.Logger
	onReady func(*Session)

	mu         sync.Mutex
	router     *routing.Router
	avatar     avatars.AvatarStream
	stopAvatar context.CancelFunc
	said       map[uint32]*voiced       // replies an avatar is voicing, or was
	ahead      map[uint32]time.Duration // how far into a reply the page's own count begins
	closed     bool

	video     *webrtc.TrackLocalStaticSample
	peer      *webrtc.PeerConnection
	connected atomic.Bool  // the page is receiving the video
	lastFrame atomic.Int64 // when the avatar last sent video, in unix nanoseconds
	steady    time.Time    // since when video has been arriving without a gap
}

// New makes a session between a page and an engine. onReady is called once the engine has
// named the session, which is when it can be looked up by that ID.
func New(page, engine Conn, source AvatarSource, log *slog.Logger, onReady func(*Session)) (*Session, error) {
	video, err := webrtc.NewTrackLocalStaticSample(
		webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeVP8}, "face", "avatar-labs")
	if err != nil {
		return nil, err
	}
	return &Session{
		page: &conn{Conn: page}, engine: &conn{Conn: engine},
		avatars: source, log: log, onReady: onReady,
		router: routing.NewRouter(nil), video: video,
		said: map[uint32]*voiced{}, ahead: map[uint32]time.Duration{},
	}, nil
}

// Run carries the call until either end hangs up.
func (c *Session) Run(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{}, 2)
	go func() { c.fromPage(); done <- struct{}{} }()
	go func() { c.fromEngine(); done <- struct{}{} }()
	go c.watch(ctx)
	<-done
	c.close()
}

func (c *Session) close() {
	c.mu.Lock()
	c.closed = true
	if c.stopAvatar != nil {
		c.stopAvatar()
	}
	for _, reply := range c.said {
		reply.halt()
	}
	peer := c.peer
	c.mu.Unlock()
	c.page.Close()
	c.engine.Close()
	if peer != nil {
		peer.Close()
	}
}

func (v *voiced) halt() {
	select {
	case <-v.stop:
	default:
		close(v.stop)
	}
}

// -- from the page -------------------------------------------------------------------------

func (c *Session) fromPage() {
	first := true
	for {
		kind, data, err := c.page.ReadMessage()
		if err != nil {
			c.log.Info("the page hung up", "call", c.ID, "how", err.Error())
			return
		}
		if kind != textFrame {
			if c.engine.send(kind, data) != nil { // the microphone
				return
			}
			continue
		}
		var message map[string]any
		if json.Unmarshal(data, &message) != nil {
			continue
		}
		if first {
			first = false
			data = c.offerTheTool(message)
		}
		switch message["type"] {
		case "playback":
			data = c.heardByPage(message)
		case "face": // the person at the page chose a face themselves
			name, _ := message["face"].(string)
			c.SetAvatar(name)
			continue
		}
		if c.engine.send(textFrame, data) != nil {
			return
		}
	}
}

// offerTheTool adds set_face to the tools the page declares at the start, so the agent can
// change its own avatar. To the engine it is one more of the page's tools.
func (c *Session) offerTheTool(start map[string]any) []byte {
	faces := append([]string{NoAvatar}, c.avatars.Names()...)
	tool := map[string]any{
		"name": SetAvatarTool,
		"description": "Change the face you are seen with, or be heard without one, when they ask " +
			"to see you, to see someone else, or for voice only. A face's name may be misheard " +
			"(\"Solar\" for Sol): choose the nearest. Say in a few words that you are changing, " +
			"as you would for a change of voice.",
		"parameters": map[string]any{
			"type":       "object",
			"properties": map[string]any{"face": map[string]any{"type": "string", "enum": faces}},
			"required":   []string{"face"},
		},
		"kind": "act", "speech": "never",
	}
	tools, _ := start["client_tools"].([]any)
	start["client_tools"] = append(tools, tool)
	data, _ := json.Marshal(start)
	return data
}

// heardByPage passes on the page's playback count. When the page is finishing a reply an
// avatar began, its count starts where the avatar stopped.
func (c *Session) heardByPage(report map[string]any) []byte {
	id := replyID(report)
	started, _ := report["started"].(bool)
	finished, _ := report["done"].(bool)

	c.mu.Lock()
	ahead, handedOver := c.ahead[id]
	current := c.avatar
	if finished {
		c.router.Ended(id)
		delete(c.ahead, id)
		delete(c.said, id)
	}
	c.mu.Unlock()

	if current != nil && !current.CarriesSound() {
		if started {
			current.Speaking(true)
		} else if finished {
			current.Speaking(false)
		}
	}
	if handedOver {
		seconds, _ := report["seconds"].(float64)
		report["seconds"] = seconds + ahead.Seconds()
		delete(report, "started") // the reply began on the face, and the engine was told then
	}
	data, _ := json.Marshal(report)
	return data
}

// -- from the engine -----------------------------------------------------------------------

func (c *Session) fromEngine() {
	for {
		kind, data, err := c.engine.ReadMessage()
		if err != nil {
			c.log.Info("the engine hung up", "call", c.ID, "how", err.Error())
			return
		}
		if kind != textFrame {
			if c.voice(data) != nil {
				return
			}
			continue
		}
		var message map[string]any
		if json.Unmarshal(data, &message) != nil {
			continue
		}
		switch message["type"] {
		case "ready":
			c.ID, _ = message["session"].(string)
			message["faces"] = c.avatars.Names() // the page is told what there is to wear
			data, _ = json.Marshal(message)
			if c.onReady != nil {
				c.onReady(c)
			}
		case "tool_call":
			if message["name"] == SetAvatarTool {
				c.asked(message)
				continue // ours to answer: the page never sees it
			}
		case "reply_end":
			c.mu.Lock()
			if reply := c.said[replyID(message)]; reply != nil {
				reply.ended = true
			}
			c.mu.Unlock()
		case "clear": // the listener talked over the agent
			id := replyID(message)
			c.mu.Lock()
			if reply := c.said[id]; reply != nil {
				reply.halt()
				delete(c.said, id)
			}
			c.router.Ended(id)
			current := c.avatar
			c.mu.Unlock()
			if current != nil {
				current.Hush()
			}
		}
		if c.page.send(textFrame, data) != nil {
			return
		}
	}
}

// voice routes a piece of a reply's voice: four bytes of reply number, then the sound.
func (c *Session) voice(frame []byte) error {
	if len(frame) < 4 {
		return nil
	}
	id := binary.LittleEndian.Uint32(frame)
	c.mu.Lock()
	destination := c.router.Route(id)
	if destination == routing.ToPage {
		c.mu.Unlock()
		return c.page.send(soundFrame, frame)
	}
	reply, begun := c.said[id]
	if !begun {
		reply = &voiced{stop: make(chan struct{})}
		c.said[id] = reply
		go c.report(id, reply)
	}
	reply.pcm = append(reply.pcm, frame[4:]...)
	current := c.avatar
	c.mu.Unlock()
	current.Hear(id, frame[4:])
	return nil
}

// report tells the engine how much of a reply the avatar has said, as the page would for a
// reply it played, so an interrupted reply is remembered only as far as it was heard.
func (c *Session) report(id uint32, reply *voiced) {
	began := time.Now()
	c.engine.say(map[string]any{"type": "playback", "id": id, "seconds": 0, "started": true})
	tick := time.NewTicker(reportEvery)
	defer tick.Stop()
	for {
		select {
		case <-reply.stop:
			return
		case <-tick.C:
		}
		c.mu.Lock()
		length := seconds(len(reply.pcm))
		ended := reply.ended
		c.mu.Unlock()
		said := time.Since(began)
		if ended && said >= length {
			c.engine.say(map[string]any{"type": "playback", "id": id, "seconds": length.Seconds(), "done": true})
			c.mu.Lock()
			c.router.Ended(id)
			delete(c.said, id)
			c.mu.Unlock()
			return
		}
		c.engine.say(map[string]any{"type": "playback", "id": id, "seconds": min(said, length).Seconds()})
	}
}

// handBack gives the page the rest of a reply whose avatar has stalled.
func (c *Session) handBack(h *routing.Handback) {
	c.mu.Lock()
	reply := c.said[h.Reply]
	if reply == nil {
		c.mu.Unlock()
		return
	}
	reply.halt()
	from := min(int(h.From.Seconds()*VoiceRate)*2, len(reply.pcm))
	rest := append([]byte(nil), reply.pcm[from:]...)
	ended := reply.ended
	c.ahead[h.Reply] = seconds(from)
	delete(c.said, h.Reply)
	c.mu.Unlock()

	c.log.Info("handed a reply back to the page", "call", c.ID, "reply", h.Reply, "from_seconds", h.From.Seconds())
	for len(rest) > 0 {
		part := rest[:min(handoverPart, len(rest))]
		rest = rest[len(part):]
		frame := binary.LittleEndian.AppendUint32(make([]byte, 0, 4+len(part)), h.Reply)
		if c.page.send(soundFrame, append(frame, part...)) != nil {
			return
		}
	}
	if ended { // the page was never told this reply ended, because the face was saying it
		c.page.say(map[string]any{"type": "reply_end", "id": h.Reply})
	}
}

// -- the avatar ----------------------------------------------------------------------------

// asked carries out the agent's set_face call and tells it what happened.
func (c *Session) asked(call map[string]any) {
	arguments, _ := call["arguments"].(map[string]any)
	name, _ := arguments["face"].(string)
	result, failed := "", false
	if err := c.SetAvatar(name); err != nil {
		result, failed = err.Error()+". Nothing has changed.", true
	} else if name == NoAvatar {
		result = "You are heard and not seen now."
	} else {
		result = fmt.Sprintf("You are wearing the face called %s. It appears in a moment; carry on talking.", name)
	}
	c.engine.say(map[string]any{"type": "tool_result", "id": call["id"], "result": result, "is_error": failed})
}

// SetAvatar changes the avatar, or takes it off ("none"). The call carries on either way.
func (c *Session) SetAvatar(name string) error {
	var next avatars.AvatarStream
	name = c.avatars.Resolve(name)
	if name != NoAvatar && name != "" {
		made, err := c.avatars.NewStream(name)
		if err != nil {
			return err
		}
		next = made
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	if c.stopAvatar != nil {
		c.stopAvatar()
	}
	handover := c.router.RemoveAvatar()
	c.avatar, c.stopAvatar = next, nil
	c.lastFrame.Store(0)
	c.steady = time.Time{}
	if next != nil {
		ctx, cancel := context.WithCancel(context.Background())
		c.stopAvatar = cancel
		c.router.SetAvatar(next.Name(), next.CarriesSound())
		go c.show(ctx, next)
	}
	c.mu.Unlock()

	if handover != nil {
		c.handBack(handover)
	}
	c.log.Info("avatar changed", "call", c.ID, "avatar", name)
	c.tellThePage()
	return nil
}

// show runs an avatar until it is taken off. An avatar that fails has stalled.
func (c *Session) show(ctx context.Context, stream avatars.AvatarStream) {
	err := stream.Show(ctx, func(frame []byte, shown time.Duration) error {
		c.lastFrame.Store(time.Now().UnixNano())
		return c.video.WriteSample(media.Sample{Data: frame, Duration: shown})
	})
	if err != nil && ctx.Err() == nil {
		c.log.Warn("avatar failed", "call", c.ID, "avatar", stream.Name(), "error", err)
		c.stalled("the face failed")
	}
}

// watch notices the avatar's video stopping and starting again.
func (c *Session) watch(ctx context.Context) {
	tick := time.NewTicker(watchEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			c.look(now)
		}
	}
}

func (c *Session) look(now time.Time) {
	c.mu.Lock()
	if c.avatar == nil {
		c.mu.Unlock()
		return
	}
	last := c.lastFrame.Load()
	arriving := c.connected.Load() && last != 0 && now.Sub(time.Unix(0, last)) < stalledAfter
	_, seen, _ := c.router.Seen()
	if !arriving {
		c.steady = time.Time{}
		c.mu.Unlock()
		if seen {
			c.stalled("the video stopped")
		}
		return
	}
	if c.steady.IsZero() {
		c.steady = now
	}
	back := !seen && now.Sub(c.steady) >= steadyFor && c.router.Alive()
	c.mu.Unlock()
	if back {
		c.log.Info("avatar is being seen", "call", c.ID)
		c.tellThePage()
	}
}

func (c *Session) stalled(why string) {
	c.mu.Lock()
	handover := c.router.Stalled(why)
	current := c.avatar
	c.mu.Unlock()
	if counted, ok := current.(avatars.StallReporter); ok {
		counted.ReportStall() // a pooled avatar counts it against the provider drawing it
	}
	c.log.Info("fell back to voice", "call", c.ID, "why", why)
	if handover != nil {
		c.handBack(handover)
	}
	c.tellThePage()
}

// tellThePage says which avatar is on and whether it can be seen.
func (c *Session) tellThePage() {
	c.mu.Lock()
	name, seen, why := c.router.Seen()
	current := c.avatar
	c.mu.Unlock()
	if name == "" {
		name = NoAvatar
	}
	message := map[string]any{"type": "face", "face": name, "seen": seen, "why": why}
	if drawn, ok := current.(avatars.ProviderNamer); ok {
		message["provider"] = drawn.ProviderName()
	}
	c.page.say(message)
}

// refresh asks the avatar for a frame that stands alone, if it can give one on request.
func (c *Session) refresh() {
	c.mu.Lock()
	current := c.avatar
	c.mu.Unlock()
	if refreshable, ok := current.(avatars.Refresher); ok {
		refreshable.Refresh()
	}
}

// SimulateOutage stops the avatar's video for a while, if it can: the lab's way of showing
// what a call does when a provider's video goes.
func (c *Session) SimulateOutage(d time.Duration) bool {
	c.mu.Lock()
	current := c.avatar
	c.mu.Unlock()
	simulator, ok := current.(avatars.OutageSimulator)
	if ok {
		simulator.SimulateOutage(d)
	}
	return ok
}

// -- the video -----------------------------------------------------------------------------

// AcceptVideo answers the page's WebRTC offer to receive the avatar's video.
func (c *Session) AcceptVideo(offer string) (string, error) {
	peer, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		return "", err
	}
	sender, err := peer.AddTrack(c.video)
	if err != nil {
		peer.Close()
		return "", err
	}
	go func() { // what the page reports back about the video
		for {
			reports, _, err := sender.ReadRTCP()
			if err != nil {
				return
			}
			for _, report := range reports {
				switch report.(type) {
				case *rtcp.PictureLossIndication, *rtcp.FullIntraRequest:
					c.refresh() // it has lost the picture and needs a whole frame to start again
				}
			}
		}
	}()
	peer.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		c.connected.Store(state == webrtc.PeerConnectionStateConnected)
	})
	if err := peer.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: offer}); err != nil {
		peer.Close()
		return "", err
	}
	answer, err := peer.CreateAnswer(nil)
	if err != nil {
		peer.Close()
		return "", err
	}
	gathered := webrtc.GatheringCompletePromise(peer)
	if err := peer.SetLocalDescription(answer); err != nil {
		peer.Close()
		return "", err
	}
	<-gathered // one answer with every address in it: no trickle to carry

	c.mu.Lock()
	old := c.peer
	c.peer = peer
	c.mu.Unlock()
	if old != nil {
		old.Close()
	}
	return peer.LocalDescription().SDP, nil
}

// -- small things --------------------------------------------------------------------------

func replyID(message map[string]any) uint32 {
	id, _ := message["id"].(float64)
	return uint32(id)
}

func seconds(bytes int) time.Duration {
	return time.Duration(bytes/2) * time.Second / VoiceRate
}
