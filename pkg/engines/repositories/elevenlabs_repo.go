package enginerepo

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/ifere/avatar-labs/pkg/engines"
)

// ElevenLabsRepo is an ElevenLabs conversational agent as a voice engine, translated to and from
// the lab's protocol as it passes. Differences that do not carry across: the agent's tools are
// set on the agent (a tool the page declares, set_face included, works only if the agent has
// one of that name); ElevenLabs counts playback itself, so the page's reports are not passed
// on; and the model can be chosen per call only if the agent allows that override.
type ElevenLabsRepo struct {
	Key    string            // the account's API key
	Agents map[string]string // the lab's name for an agent -> its ElevenLabs id
	Offers []string          // the models a call may ask for
	API    string            // https://api.elevenlabs.io unless told otherwise
}

const replyIdle = 700 * time.Millisecond // no more sound for this long, and a reply is over

func (e *ElevenLabsRepo) Name() string     { return "elevenlabs" }
func (e *ElevenLabsRepo) Models() []string { return e.Offers }

// Dial asks ElevenLabs for a signed URL for the agent (which keeps the key on this side) and
// opens the conversation there.
func (e *ElevenLabsRepo) Dial(ctx context.Context, asked engines.CallRequest) (engines.EngineConnection, error) {
	agent, known := e.Agents[asked.Agent]
	if !known {
		return nil, fmt.Errorf("elevenlabs has no agent for %q", asked.Agent)
	}
	api := strings.TrimRight(e.API, "/")
	if api == "" {
		api = "https://api.elevenlabs.io"
	}
	request, _ := http.NewRequestWithContext(ctx, http.MethodGet,
		api+"/v1/convai/conversation/get-signed-url?agent_id="+url.QueryEscape(agent), nil)
	request.Header.Set("xi-api-key", e.Key)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("elevenlabs refused a conversation (%d)", response.StatusCode)
	}
	var given struct {
		SignedURL string `json:"signed_url"`
	}
	if err := json.NewDecoder(response.Body).Decode(&given); err != nil {
		return nil, err
	}
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, given.SignedURL, nil)
	if err != nil {
		return nil, err
	}
	connection := &elevenConnection{
		conn: conn, model: asked.Model, out: make(chan frame, 512), gone: make(chan struct{}),
		reply: 1, heardAt: engines.CallerRate, saidAt: engines.CallerRate,
	}
	go connection.listen()
	return connection, nil
}

type frame struct {
	kind int
	data []byte
}

// elevenConnection is one conversation: the lab's protocol on one side, ElevenLabs' on the other.
type elevenConnection struct {
	conn  *websocket.Conn
	model string
	out   chan frame // to the gateway, in the lab's protocol
	gone  chan struct{}
	once  sync.Once
	send  sync.Mutex // ElevenLabs' socket takes one writer at a time

	mu      sync.Mutex
	reply   uint32      // the number of the reply being said now, or of the next one
	saying  bool        // sound for that reply has been passed on
	idle    *time.Timer // ends a reply that ElevenLabs did not mark as ended
	heardAt int         // the rate ElevenLabs wants the caller's sound at
	saidAt  int         // the rate its agent's sound arrives at
}

func (l *elevenConnection) ReadMessage() (int, []byte, error) {
	select {
	case f := <-l.out:
		return f.kind, f.data, nil
	case <-l.gone:
	}
	select { // gone, but whatever it said last is still to be read: why it went, usually
	case f := <-l.out:
		return f.kind, f.data, nil
	default:
		return 0, nil, io.EOF
	}
}

func (l *elevenConnection) Close() error {
	l.once.Do(func() { close(l.gone) })
	return l.conn.Close()
}

func (l *elevenConnection) emit(kind int, data []byte) {
	select {
	case l.out <- frame{kind, data}:
	case <-l.gone:
	}
}

func (l *elevenConnection) say(message map[string]any) {
	data, _ := json.Marshal(message)
	l.emit(engines.Text, data)
}

func (l *elevenConnection) tell(message map[string]any) error {
	l.send.Lock()
	defer l.send.Unlock()
	return l.conn.WriteJSON(message)
}

// -- from the gateway, in the lab's protocol, to ElevenLabs ------------------------------------

func (l *elevenConnection) WriteMessage(kind int, data []byte) error {
	if kind == engines.Sound {
		l.mu.Lock()
		rate := l.heardAt
		l.mu.Unlock()
		return l.tell(map[string]any{"user_audio_chunk": base64.StdEncoding.EncodeToString(resampled(data, engines.CallerRate, rate))})
	}
	var message map[string]any
	if json.Unmarshal(data, &message) != nil {
		return nil
	}
	switch message["type"] {
	case "start":
		begin := map[string]any{"type": "conversation_initiation_client_data"}
		if l.model != "" {
			begin["conversation_config_override"] = map[string]any{
				"agent": map[string]any{"prompt": map[string]any{"llm": l.model}},
			}
		}
		if variables, ok := message["variables"].(map[string]any); ok && len(variables) > 0 {
			begin["dynamic_variables"] = variables
		}
		return l.tell(begin)
	case "tool_result":
		failed, _ := message["is_error"].(bool)
		return l.tell(map[string]any{
			"type": "client_tool_result", "tool_call_id": message["id"],
			"result": fmt.Sprint(message["result"]), "is_error": failed,
		})
	case "context":
		update := map[string]any{"type": "contextual_update", "text": message["text"]}
		if id, ok := message["id"].(string); ok && id != "" {
			update["context_id"] = id
		}
		return l.tell(update)
	case "user_message":
		return l.tell(map[string]any{"type": "user_message", "text": message["text"]})
	case "activity":
		return l.tell(map[string]any{"type": "user_activity"})
	case "hangup":
		return l.Close()
	}
	return nil // reports of playback and the like: ElevenLabs keeps its own count
}

// -- from ElevenLabs, to the gateway in the lab's protocol -----------------------------------

func (l *elevenConnection) listen() {
	defer l.Close()
	for {
		var event map[string]json.RawMessage
		if err := l.conn.ReadJSON(&event); err != nil {
			// ElevenLabs gives its reason as it closes (no credit left, an override the agent
			// does not allow): the page is told in those words.
			var closed *websocket.CloseError
			if errors.As(err, &closed) && closed.Text != "" {
				l.say(map[string]any{"type": "error", "message": "ElevenLabs ended the call: " + closed.Text})
			}
			l.say(map[string]any{"type": "bye", "reason": "the engine hung up"})
			return
		}
		var kind string
		json.Unmarshal(event["type"], &kind)
		switch kind {
		case "conversation_initiation_metadata":
			var about struct {
				ID   string `json:"conversation_id"`
				Said string `json:"agent_output_audio_format"`
				Hear string `json:"user_input_audio_format"`
			}
			json.Unmarshal(event["conversation_initiation_metadata_event"], &about)
			said, okSaid := pcmRate(about.Said)
			heard, okHeard := pcmRate(about.Hear)
			if !okSaid || !okHeard {
				l.say(map[string]any{"type": "error", "message": "This ElevenLabs agent is set to a sound format the lab cannot carry (" + about.Said + ", " + about.Hear + "). Set it to PCM."})
				return
			}
			l.mu.Lock()
			l.saidAt, l.heardAt = said, heard
			l.mu.Unlock()
			l.say(map[string]any{
				"type": "ready", "session": about.ID,
				"engines": map[string]any{"voice": "elevenlabs", "llm": orOwn(l.model)},
			})
		case "audio":
			var sound struct {
				Audio string `json:"audio_base_64"`
				Final bool   `json:"is_final"`
			}
			json.Unmarshal(event["audio_event"], &sound)
			pcm, err := base64.StdEncoding.DecodeString(sound.Audio)
			if err == nil && len(pcm) > 0 {
				l.sound(pcm)
			}
			if sound.Final {
				l.endReply()
			}
		case "agent_response":
			var said struct {
				Text string `json:"agent_response"`
			}
			json.Unmarshal(event["agent_response_event"], &said)
			l.mu.Lock()
			id := l.reply
			l.mu.Unlock()
			l.say(map[string]any{"type": "reply", "id": id, "text": said.Text})
		case "user_transcript":
			var heard struct {
				Text string `json:"user_transcript"`
			}
			json.Unmarshal(event["user_transcription_event"], &heard)
			l.say(map[string]any{"type": "transcript", "text": heard.Text, "final": true})
		case "interruption":
			l.interrupted()
		case "client_tool_call":
			var call struct {
				Name string         `json:"tool_name"`
				ID   string         `json:"tool_call_id"`
				With map[string]any `json:"parameters"`
			}
			json.Unmarshal(event["client_tool_call"], &call)
			l.say(map[string]any{"type": "tool_call", "id": call.ID, "name": call.Name, "arguments": call.With})
		case "ping":
			var ping struct {
				ID int `json:"event_id"`
			}
			json.Unmarshal(event["ping_event"], &ping)
			l.tell(map[string]any{"type": "pong", "event_id": ping.ID})
		case "client_error":
			var wrong struct {
				Message string `json:"message"`
			}
			json.Unmarshal(event["client_error"], &wrong)
			l.say(map[string]any{"type": "error", "message": wrong.Message})
		}
	}
}

// sound passes on a piece of the agent's voice as part of the reply being said.
func (l *elevenConnection) sound(pcm []byte) {
	l.mu.Lock()
	id, rate := l.reply, l.saidAt
	l.saying = true
	if l.idle != nil {
		l.idle.Stop()
	}
	l.idle = time.AfterFunc(replyIdle, l.endReply)
	l.mu.Unlock()
	l.emit(engines.Sound, append(binary.LittleEndian.AppendUint32(nil, id), resampled(pcm, rate, engines.AgentRate)...))
}

// endReply closes the reply being said. ElevenLabs marks a reply's last piece of sound; if it
// does not, a pause in the sound ends it.
func (l *elevenConnection) endReply() {
	l.mu.Lock()
	if !l.saying {
		l.mu.Unlock()
		return
	}
	id := l.reply
	l.saying = false
	l.reply++
	if l.idle != nil {
		l.idle.Stop()
	}
	l.mu.Unlock()
	l.say(map[string]any{"type": "reply_end", "id": id})
}

// interrupted is the caller talking over the agent: the page is told to stop what it is
// playing, and whatever comes next is a new reply.
func (l *elevenConnection) interrupted() {
	l.mu.Lock()
	if !l.saying {
		l.mu.Unlock()
		return
	}
	id := l.reply
	l.saying = false
	l.reply++
	if l.idle != nil {
		l.idle.Stop()
	}
	l.mu.Unlock()
	l.say(map[string]any{"type": "clear", "id": id})
}

// -- sound -----------------------------------------------------------------------------------

// pcmRate reads a rate from a format such as "pcm_16000". Only PCM can be carried.
func pcmRate(format string) (int, bool) {
	rate, err := strconv.Atoi(strings.TrimPrefix(format, "pcm_"))
	return rate, strings.HasPrefix(format, "pcm_") && err == nil && rate > 0
}

// resampled is 16-bit mono sound at another rate, each new sample found on the line between
// the two old ones around it. That is enough for speech; each piece is done on its own, so
// where two pieces meet the join is not exact.
func resampled(pcm []byte, from, to int) []byte {
	if from == to || len(pcm) < 4 {
		return pcm
	}
	in := len(pcm) / 2
	out := in * to / from
	result := make([]byte, out*2)
	for i := range out {
		at := float64(i) * float64(from) / float64(to)
		left := min(int(at), in-1)
		right := min(left+1, in-1)
		a := float64(int16(binary.LittleEndian.Uint16(pcm[left*2:])))
		b := float64(int16(binary.LittleEndian.Uint16(pcm[right*2:])))
		binary.LittleEndian.PutUint16(result[i*2:], uint16(int16(a+(b-a)*(at-float64(left)))))
	}
	return result
}

func orOwn(model string) string {
	if model == "" {
		return "the agent's own"
	}
	return model
}
