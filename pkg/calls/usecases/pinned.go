package callusecase

import (
	"encoding/json"

	"github.com/ifere/avatar-labs/pkg/calls/session"
	"github.com/ifere/avatar-labs/pkg/engines"
)

// pinned is the page's end of a call with its first message made to agree with what the
// project allows: the agent is the one the call was placed for, and the project's key, which
// is for the gateway, is not passed on to the engine.
type pinned struct {
	session.Conn
	agent string
	first bool
}

func pin(page session.Conn, agent string) *pinned {
	return &pinned{Conn: page, agent: agent, first: true}
}

func (p *pinned) ReadMessage() (int, []byte, error) {
	kind, data, err := p.Conn.ReadMessage()
	if err != nil || !p.first || kind != engines.Text {
		return kind, data, err
	}
	p.first = false
	var start map[string]any
	if json.Unmarshal(data, &start) != nil {
		return kind, data, nil
	}
	start["agent"] = p.agent
	delete(start, "key")
	if inner, ok := start["start"].(map[string]any); ok {
		delete(inner, "key")
	}
	rewritten, err := json.Marshal(start)
	if err != nil {
		return kind, data, nil
	}
	return kind, rewritten, nil
}
