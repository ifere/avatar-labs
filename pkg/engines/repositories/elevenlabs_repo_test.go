package enginerepo

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/ifere/avatar-labs/pkg/engines"
)

// eleven stands in for ElevenLabs: it hands out a signed URL and holds one conversation, in
// their protocol, with whatever dials it.
type eleven struct {
	server *httptest.Server
	key    string              // the key it was asked with
	agent  string              // the agent it was asked for
	got    chan map[string]any // what the conversation was sent
	say    chan map[string]any // what it should send next
}

func newEleven(t *testing.T) *eleven {
	e := &eleven{got: make(chan map[string]any, 64), say: make(chan map[string]any, 64)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/convai/conversation/get-signed-url", func(w http.ResponseWriter, r *http.Request) {
		e.key, e.agent = r.Header.Get("xi-api-key"), r.URL.Query().Get("agent_id")
		json.NewEncoder(w).Encode(map[string]string{"signed_url": "ws" + strings.TrimPrefix(e.server.URL, "http") + "/talk?token=once"})
	})
	mux.HandleFunc("GET /talk", func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		go func() {
			for message := range e.say {
				conn.WriteJSON(message)
			}
		}()
		for {
			var message map[string]any
			if conn.ReadJSON(&message) != nil {
				return
			}
			e.got <- message
		}
	})
	e.server = httptest.NewServer(mux)
	t.Cleanup(e.server.Close)
	return e
}

func (e *eleven) next(t *testing.T) map[string]any {
	t.Helper()
	select {
	case message := <-e.got:
		return message
	case <-time.After(2 * time.Second):
		t.Fatal("ElevenLabs was sent nothing")
		return nil
	}
}

func dial(t *testing.T, e *eleven, model string) engines.EngineConnection {
	t.Helper()
	engine := &ElevenLabsRepo{Key: "k", Agents: map[string]string{"guide": "agent_123"}, API: e.server.URL, Offers: []string{"gpt-4o"}}
	line, err := engine.Dial(context.Background(), engines.CallRequest{Agent: "guide", Model: model})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { line.Close() })
	return line
}

func read(t *testing.T, line engines.EngineConnection) (int, map[string]any, []byte) {
	t.Helper()
	type result struct {
		kind int
		data []byte
	}
	done := make(chan result, 1)
	go func() { kind, data, _ := line.ReadMessage(); done <- result{kind, data} }()
	select {
	case r := <-done:
		var message map[string]any
		if r.kind == engines.Text {
			json.Unmarshal(r.data, &message)
		}
		return r.kind, message, r.data
	case <-time.After(2 * time.Second):
		t.Fatal("the line said nothing")
		return 0, nil, nil
	}
}

func write(t *testing.T, line engines.EngineConnection, message map[string]any) {
	t.Helper()
	data, _ := json.Marshal(message)
	if err := line.WriteMessage(engines.Text, data); err != nil {
		t.Fatal(err)
	}
}

func silence(samples int) string { return base64.StdEncoding.EncodeToString(make([]byte, samples*2)) }

func begun(t *testing.T, e *eleven, line engines.EngineConnection) {
	t.Helper()
	write(t, line, map[string]any{"type": "start", "agent": "guide"})
	e.next(t)
	e.say <- map[string]any{"type": "conversation_initiation_metadata", "conversation_initiation_metadata_event": map[string]any{
		"conversation_id": "conv_9", "agent_output_audio_format": "pcm_16000", "user_input_audio_format": "pcm_16000"}}
	if _, ready, _ := read(t, line); ready["type"] != "ready" || ready["session"] != "conv_9" {
		t.Fatalf("ready = %v", ready)
	}
}

func TestTheKeyStaysOnThisSideAndTheConversationOpensAtASignedURL(t *testing.T) {
	e := newEleven(t)
	dial(t, e, "")
	if e.key != "k" || e.agent != "agent_123" {
		t.Fatalf("asked with key %q for agent %q", e.key, e.agent)
	}
}

func TestAnAgentItDoesNotKnowIsRefusedBeforeAnythingIsDialled(t *testing.T) {
	e := newEleven(t)
	engine := &ElevenLabsRepo{Key: "k", Agents: map[string]string{"guide": "agent_123"}, API: e.server.URL}
	if _, err := engine.Dial(context.Background(), engines.CallRequest{Agent: "stranger"}); err == nil {
		t.Fatal("it dialled for an agent it has no id for")
	}
}

func TestTheModelAskedForIsSentAsAnOverrideAndOtherwiseNothingIs(t *testing.T) {
	e := newEleven(t)
	line := dial(t, e, "gpt-4o")
	write(t, line, map[string]any{"type": "start", "agent": "guide", "variables": map[string]any{"caller": "Ada"}})
	begin := e.next(t)
	llm := begin["conversation_config_override"].(map[string]any)["agent"].(map[string]any)["prompt"].(map[string]any)["llm"]
	if begin["type"] != "conversation_initiation_client_data" || llm != "gpt-4o" {
		t.Fatalf("begin = %v", begin)
	}
	if begin["dynamic_variables"].(map[string]any)["caller"] != "Ada" {
		t.Fatalf("the page's variables were not passed on: %v", begin)
	}

	own := dial(t, newEleven(t), "")
	_ = own
	e2 := newEleven(t)
	plain := dial(t, e2, "")
	write(t, plain, map[string]any{"type": "start", "agent": "guide"})
	if begin := e2.next(t); begin["conversation_config_override"] != nil {
		t.Fatalf("an override was sent for the agent's own model: %v", begin)
	}
}

func TestTheCallersSoundGoesUpAsElevenLabsWantsIt(t *testing.T) {
	e := newEleven(t)
	line := dial(t, e, "")
	begun(t, e, line)
	line.WriteMessage(engines.Sound, []byte{1, 0, 2, 0})
	if chunk := e.next(t); chunk["user_audio_chunk"] != base64.StdEncoding.EncodeToString([]byte{1, 0, 2, 0}) {
		t.Fatalf("chunk = %v", chunk)
	}
}

func TestAReplyArrivesAsWordsThenSoundAtTheLabsRateThenItsEnd(t *testing.T) {
	e := newEleven(t)
	line := dial(t, e, "")
	begun(t, e, line)
	e.say <- map[string]any{"type": "agent_response", "agent_response_event": map[string]any{"agent_response": "Hello there.", "event_id": 1, "response_id": "r1"}}
	e.say <- map[string]any{"type": "audio", "audio_event": map[string]any{"audio_base_64": silence(1600), "event_id": 1}}
	e.say <- map[string]any{"type": "audio", "audio_event": map[string]any{"audio_base_64": silence(1600), "event_id": 2, "is_final": true}}

	if _, words, _ := read(t, line); words["type"] != "reply" || words["text"] != "Hello there." || words["id"] != float64(1) {
		t.Fatalf("words = %v", words)
	}
	for range 2 {
		kind, _, sound := read(t, line)
		if kind != engines.Sound || binary.LittleEndian.Uint32(sound) != 1 || len(sound) != 4+2400*2 {
			t.Fatalf("a tenth of a second at 16 kHz should arrive as 2400 samples at 24 kHz under reply 1; got kind %d, %d bytes", kind, len(sound))
		}
	}
	if _, end, _ := read(t, line); end["type"] != "reply_end" || end["id"] != float64(1) {
		t.Fatalf("end = %v", end)
	}

	e.say <- map[string]any{"type": "audio", "audio_event": map[string]any{"audio_base_64": silence(160), "event_id": 3}}
	if _, _, sound := read(t, line); binary.LittleEndian.Uint32(sound) != 2 {
		t.Fatal("the next reply should have the next number")
	}
	if _, end, _ := read(t, line); end["type"] != "reply_end" || end["id"] != float64(2) {
		t.Fatalf("a reply ElevenLabs did not mark as ended should end when its sound stops: %v", end)
	}
}

func TestBeingTalkedOverClearsTheReplyBeingSaid(t *testing.T) {
	e := newEleven(t)
	line := dial(t, e, "")
	begun(t, e, line)
	e.say <- map[string]any{"type": "audio", "audio_event": map[string]any{"audio_base_64": silence(160), "event_id": 1}}
	read(t, line)
	e.say <- map[string]any{"type": "interruption", "interruption_event": map[string]any{"event_id": 1}}
	if _, clear, _ := read(t, line); clear["type"] != "clear" || clear["id"] != float64(1) {
		t.Fatalf("clear = %v", clear)
	}
}

func TestAToolIsAskedForAndAnsweredInEachSidesOwnWords(t *testing.T) {
	e := newEleven(t)
	line := dial(t, e, "")
	begun(t, e, line)
	e.say <- map[string]any{"type": "client_tool_call", "client_tool_call": map[string]any{
		"tool_name": "set_face", "tool_call_id": "tc1", "parameters": map[string]any{"face": "sol"}, "event_id": 4, "expects_response": true}}
	_, call, _ := read(t, line)
	if call["type"] != "tool_call" || call["name"] != "set_face" || call["id"] != "tc1" || call["arguments"].(map[string]any)["face"] != "sol" {
		t.Fatalf("call = %v", call)
	}
	write(t, line, map[string]any{"type": "tool_result", "id": "tc1", "result": "You are wearing sol.", "is_error": false})
	if result := e.next(t); result["type"] != "client_tool_result" || result["tool_call_id"] != "tc1" || result["is_error"] != false {
		t.Fatalf("result = %v", result)
	}
}

func TestWhatWasHeardAndAPingAreHandled(t *testing.T) {
	e := newEleven(t)
	line := dial(t, e, "")
	begun(t, e, line)
	e.say <- map[string]any{"type": "ping", "ping_event": map[string]any{"event_id": 7}}
	if pong := e.next(t); pong["type"] != "pong" || pong["event_id"] != float64(7) {
		t.Fatalf("pong = %v", pong)
	}
	e.say <- map[string]any{"type": "user_transcript", "user_transcription_event": map[string]any{"user_transcript": "next slide", "event_id": 8}}
	if _, heard, _ := read(t, line); heard["type"] != "transcript" || heard["text"] != "next slide" || heard["final"] != true {
		t.Fatalf("heard = %v", heard)
	}
	write(t, line, map[string]any{"type": "playback", "id": 1, "seconds": 0.4}) // not ElevenLabs' business
	write(t, line, map[string]any{"type": "context", "text": "slide 3 is showing", "id": "slide"})
	if update := e.next(t); update["type"] != "contextual_update" || update["context_id"] != "slide" {
		t.Fatalf("the first thing sent after the ping should be the update, not the playback report: %v", update)
	}
}

func TestASoundFormatItCannotCarryIsSaidPlainly(t *testing.T) {
	e := newEleven(t)
	line := dial(t, e, "")
	write(t, line, map[string]any{"type": "start", "agent": "guide"})
	e.next(t)
	e.say <- map[string]any{"type": "conversation_initiation_metadata", "conversation_initiation_metadata_event": map[string]any{
		"conversation_id": "c", "agent_output_audio_format": "ulaw_8000", "user_input_audio_format": "pcm_16000"}}
	if _, wrong, _ := read(t, line); wrong["type"] != "error" || !strings.Contains(wrong["message"].(string), "ulaw_8000") {
		t.Fatalf("wrong = %v", wrong)
	}
}
