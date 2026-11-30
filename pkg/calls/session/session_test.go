package session

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ifere/avatar-labs/pkg/avatars"
)

// -- a call with both ends in the test's hands ------------------------------------------------

type frame struct {
	kind int
	data []byte
}

// end is one end of a wire: what the gateway reads from it, and what the gateway wrote to it.
type end struct {
	toGateway   chan frame
	fromGateway chan frame
	once        sync.Once
	gone        chan struct{}
}

func newEnd() *end {
	return &end{toGateway: make(chan frame, 64), fromGateway: make(chan frame, 256), gone: make(chan struct{})}
}

func (e *end) ReadMessage() (int, []byte, error) {
	select {
	case f := <-e.toGateway:
		return f.kind, f.data, nil
	case <-e.gone:
		return 0, nil, io.EOF
	}
}

func (e *end) WriteMessage(kind int, data []byte) error {
	select {
	case e.fromGateway <- frame{kind, append([]byte(nil), data...)}:
		return nil
	case <-e.gone:
		return errors.New("closed")
	}
}

func (e *end) Close() error { e.once.Do(func() { close(e.gone) }); return nil }

func (e *end) says(message map[string]any) {
	data, _ := json.Marshal(message)
	e.toGateway <- frame{textFrame, data}
}

func (e *end) sounds(reply uint32, seconds float64) {
	pcm := make([]byte, int(seconds*VoiceRate)*2)
	e.toGateway <- frame{soundFrame, append(binary.LittleEndian.AppendUint32(nil, reply), pcm...)}
}

// next waits for the next thing the gateway sent this end that the test cares about.
func (e *end) next(t *testing.T, want func(frame) bool) frame {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case f := <-e.fromGateway:
			if want(f) {
				return f
			}
		case <-deadline:
			t.Fatal("the gateway never sent it")
		}
	}
}

func typed(kind string) func(frame) bool {
	return func(f frame) bool { return f.kind == textFrame && read(f)["type"] == kind }
}

func sound(f frame) bool { return f.kind == soundFrame }

func read(f frame) map[string]any {
	var message map[string]any
	json.Unmarshal(f.data, &message)
	return message
}

// talker is a face that carries sound, and can be made to stop sending video.
type talker struct {
	mu      sync.Mutex
	heard   int // bytes of voice it was given
	hushed  bool
	stopped bool
}

func (f *talker) Name() string       { return "talker" }
func (f *talker) CarriesSound() bool { return true }
func (f *talker) Speaking(bool)      {}
func (f *talker) Hush()              { f.mu.Lock(); f.hushed = true; f.mu.Unlock() }
func (f *talker) Hear(_ uint32, pcm []byte) {
	f.mu.Lock()
	f.heard += len(pcm)
	f.mu.Unlock()
}
func (f *talker) stop(on bool) { f.mu.Lock(); f.stopped = on; f.mu.Unlock() }
func (f *talker) Show(ctx context.Context, sink avatars.VideoSink) error {
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
			f.mu.Lock()
			stopped := f.stopped
			f.mu.Unlock()
			if !stopped {
				sink([]byte{0}, 20*time.Millisecond)
			}
		}
	}
}

type mover struct{ talker }

func (f *mover) Name() string       { return "mover" }
func (f *mover) CarriesSound() bool { return false }

// fixedAvatars is an AvatarSource with a set list of avatars, no pool.
type fixedAvatars map[string]func() avatars.AvatarStream

func (f fixedAvatars) Names() []string {
	names := make([]string, 0, len(f))
	for name := range f {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (f fixedAvatars) Resolve(heard string) string {
	heard = strings.ToLower(strings.TrimSpace(heard))
	for _, name := range f.Names() {
		if strings.HasPrefix(heard, name) || (len(heard) >= 3 && strings.HasPrefix(name, heard)) {
			return name
		}
	}
	return heard
}

func (f fixedAvatars) NewStream(name string) (avatars.AvatarStream, error) {
	open, known := f[name]
	if !known {
		return nil, fmt.Errorf("there is no face called %q", name)
	}
	return open(), nil
}

func begin(t *testing.T) (page, engine *end, worn *talker, c *Session) {
	t.Helper()
	page, engine, worn = newEnd(), newEnd(), &talker{}
	source := fixedAvatars{
		"talker": func() avatars.AvatarStream { return worn },
		"mover":  func() avatars.AvatarStream { return &mover{} },
	}
	c, err := New(page, engine, source, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	if err != nil {
		t.Fatal(err)
	}
	c.connected.Store(true) // as if the page were receiving the screen
	ctx, cancel := context.WithCancel(context.Background())
	go c.Run(ctx)
	t.Cleanup(cancel)
	page.says(map[string]any{"type": "start", "agent": "test"})
	engine.next(t, typed("start"))
	return page, engine, worn, c
}

func seen(t *testing.T, page *end, face string, want bool) map[string]any {
	t.Helper()
	return read(page.next(t, func(f frame) bool {
		m := read(f)
		return f.kind == textFrame && m["type"] == "face" && m["face"] == face && m["seen"] == want
	}))
}

// -- what a call must do -------------------------------------------------------------------

func TestTheAgentIsOfferedAToolToChangeItsFace(t *testing.T) {
	page, engine := newEnd(), newEnd()
	source := fixedAvatars{"ada": func() avatars.AvatarStream { return &talker{} }}
	c, _ := New(page, engine, source, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	go c.Run(context.Background())
	page.says(map[string]any{"type": "start", "agent": "test", "client_tools": []any{map[string]any{"name": "theirs"}}})

	start := read(engine.next(t, typed("start")))
	tools := start["client_tools"].([]any)
	if len(tools) != 2 || tools[0].(map[string]any)["name"] != "theirs" {
		t.Fatalf("the page's own tools were not kept: %v", tools)
	}
	ours := tools[1].(map[string]any)
	choices := ours["parameters"].(map[string]any)["properties"].(map[string]any)["face"].(map[string]any)["enum"].([]any)
	if ours["name"] != SetAvatarTool || len(choices) != 2 || choices[0] != NoAvatar || choices[1] != "ada" {
		t.Fatalf("tool = %v", ours)
	}
}

func TestWithNoAvatarItIsTheEnginesVoiceCallAndNothingElse(t *testing.T) {
	page, engine, _, _ := begin(t)
	engine.sounds(1, 0.1)
	if got := page.next(t, sound); binary.LittleEndian.Uint32(got.data) != 1 || len(got.data) != 4+4800 {
		t.Fatalf("the voice did not reach the page whole: %d bytes", len(got.data))
	}
	page.toGateway <- frame{soundFrame, []byte{1, 2, 3, 4}} // the microphone
	if got := engine.next(t, sound); string(got.data) != "\x01\x02\x03\x04" {
		t.Fatal("the microphone did not reach the engine")
	}
	page.says(map[string]any{"type": "playback", "id": 1, "seconds": 0.1, "done": true})
	if got := read(engine.next(t, typed("playback"))); got["seconds"] != 0.1 || got["done"] != true {
		t.Fatalf("playback = %v", got)
	}
}

func TestTheAgentChangesItsFaceWithATool(t *testing.T) {
	page, engine, _, _ := begin(t)
	engine.says(map[string]any{"type": "tool_call", "id": "c1", "name": SetAvatarTool, "arguments": map[string]any{"face": "talker"}})

	result := read(engine.next(t, typed("tool_result")))
	if result["id"] != "c1" || result["is_error"] != false {
		t.Fatalf("result = %v", result)
	}
	seen(t, page, "talker", false) // it is on, and not yet seen
	seen(t, page, "talker", true)  // its video has arrived
	select {
	case f := <-page.fromGateway:
		if read(f)["type"] == "tool_call" {
			t.Fatal("the page was sent a tool that is the gateway's to carry out")
		}
	default:
	}
}

func TestAFaceThatDoesNotExistIsRefusedAndTheCallCarriesOn(t *testing.T) {
	_, engine, _, _ := begin(t)
	engine.says(map[string]any{"type": "tool_call", "id": "c1", "name": SetAvatarTool, "arguments": map[string]any{"face": "nobody"}})
	if result := read(engine.next(t, typed("tool_result"))); result["is_error"] != true {
		t.Fatalf("result = %v", result)
	}
}

func TestAFaceThatCarriesSoundIsGivenTheVoiceAndTheEngineIsToldWhatItSaid(t *testing.T) {
	page, engine, worn, c := begin(t)
	c.SetAvatar("talker")
	seen(t, page, "talker", true)

	engine.sounds(5, 0.3)
	engine.says(map[string]any{"type": "reply_end", "id": 5})
	if began := read(engine.next(t, typed("playback"))); began["started"] != true || began["id"] != float64(5) {
		t.Fatalf("the engine was not told the face began: %v", began)
	}
	finished := read(engine.next(t, func(f frame) bool { return typed("playback")(f) && read(f)["done"] == true }))
	if finished["seconds"].(float64) < 0.29 {
		t.Fatalf("finished = %v", finished)
	}
	worn.mu.Lock()
	heard := worn.heard
	worn.mu.Unlock()
	if heard != 14400 {
		t.Fatalf("the face was given %d bytes of voice, not 14400", heard)
	}
	select {
	case f := <-page.fromGateway:
		if f.kind == soundFrame {
			t.Fatal("the page was sent the voice as well: it would be heard twice")
		}
	default:
	}
}

func TestWhenTheVideoStopsMidReplyThePageFinishesItFromWhereTheFaceGot(t *testing.T) {
	page, engine, worn, c := begin(t)
	c.SetAvatar("talker")
	seen(t, page, "talker", true)

	engine.sounds(5, 3.0)
	engine.says(map[string]any{"type": "reply_end", "id": 5})
	engine.next(t, typed("playback"))
	time.Sleep(500 * time.Millisecond)
	worn.stop(true) // the provider's video goes

	// The rest of the reply reaches the page first, and then the news that the face is gone.
	rest, ended := 0, false
	var fell map[string]any
	for fell == nil {
		f := page.next(t, func(frame) bool { return true })
		switch {
		case f.kind == soundFrame:
			rest += len(f.data) - 4
		case read(f)["type"] == "reply_end":
			ended = true
		case read(f)["type"] == "face" && read(f)["seen"] == false:
			fell = read(f)
		}
	}
	if fell["why"] != "the video stopped" || !ended {
		t.Fatalf("why = %v, told the reply ended = %v", fell["why"], ended)
	}
	left := float64(rest) / 2 / VoiceRate
	if left < 1.7 || left > 2.4 { // 3 s, less the half second said and the time taken to notice
		t.Fatalf("the page was given %.2f s to finish", left)
	}

	// The page counts from nought; the engine must hear the count from where the face stopped.
	page.says(map[string]any{"type": "playback", "id": 5, "seconds": 0.5, "started": true})
	report := read(engine.next(t, func(f frame) bool { return typed("playback")(f) && read(f)["seconds"].(float64) > 1.0 }))
	if got := report["seconds"].(float64); got < 3.0-left+0.45 || got > 3.0-left+0.55 {
		t.Fatalf("the engine was told %.2f s", got)
	}
	if _, again := report["started"]; again {
		t.Fatal("the engine was told the reply started twice")
	}
}

func TestTheVoiceComesBackToTheFaceForTheNextReply(t *testing.T) {
	page, engine, worn, c := begin(t)
	c.SetAvatar("talker")
	seen(t, page, "talker", true)
	worn.stop(true)
	seen(t, page, "talker", false)

	engine.sounds(6, 0.1) // said while the face is away: straight to the page
	page.next(t, sound)
	page.says(map[string]any{"type": "playback", "id": 6, "seconds": 0.1, "done": true})

	worn.stop(false) // the video is back
	seen(t, page, "talker", true)
	before := worn.heard
	engine.sounds(7, 0.1)
	engine.next(t, func(f frame) bool { return typed("playback")(f) && read(f)["id"] == float64(7) })
	worn.mu.Lock()
	defer worn.mu.Unlock()
	if worn.heard == before {
		t.Fatal("the next reply did not go to the face")
	}
}

func TestBeingTalkedOverHushesTheFace(t *testing.T) {
	page, engine, worn, c := begin(t)
	c.SetAvatar("talker")
	seen(t, page, "talker", true)
	engine.sounds(5, 2.0)
	engine.next(t, typed("playback"))
	engine.says(map[string]any{"type": "clear", "id": 5})
	page.next(t, typed("clear"))
	worn.mu.Lock()
	defer worn.mu.Unlock()
	if !worn.hushed {
		t.Fatal("the face went on talking")
	}
}

func TestAFaceThatOnlyMovesLeavesTheVoiceWithThePage(t *testing.T) {
	page, engine, _, c := begin(t)
	c.SetAvatar("mover")
	seen(t, page, "mover", true)
	engine.sounds(5, 0.1)
	page.next(t, sound)
}

func TestThePersonAtThePageCanChooseAFaceToo(t *testing.T) {
	page, _, _, _ := begin(t)
	page.says(map[string]any{"type": "face", "face": "mover"})
	seen(t, page, "mover", true)
	page.says(map[string]any{"type": "face", "face": NoAvatar})
	seen(t, page, NoAvatar, false)
}
