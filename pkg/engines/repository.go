// Package engines is the voice engines a call can be placed on.
//
// Every engine speaks one protocol to the gateway (Thibo's own); an engine with another
// protocol is translated by its repository (see ElevenLabsRepo). To add an engine, implement
// EngineRepoI and register it with the EngineUseCase.
package engines

import (
	"context"
)

// The lab's protocol has two kinds of frame, as a WebSocket does.
const (
	Text  = 1 // a JSON message
	Sound = 2 // 16-bit mono PCM: the caller's at CallerRate, the agent's at AgentRate after four bytes of reply number
)

const (
	CallerRate = 16000
	AgentRate  = 24000
)

// EngineConnection is one call on an engine, in the lab's protocol.
type EngineConnection interface {
	ReadMessage() (kind int, data []byte, err error)
	WriteMessage(kind int, data []byte) error
	Close() error
}

// CallRequest is what a call asks of an engine when it begins.
type CallRequest struct {
	Agent string // which agent, by the engine's own name for it
	Model string // which language model, or "" for the agent's own
}

// EngineRepoI is somewhere a call can be placed.
type EngineRepoI interface {
	Name() string
	// Models are the language models a call may ask this engine for, the agent's own first.
	Models() []string
	Dial(ctx context.Context, request CallRequest) (EngineConnection, error)
}
