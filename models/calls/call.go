// Package calls holds the models for a call through the gateway.
package calls

// CallStart is the page's first message: which project the call is for, and optionally which
// agent, engine and model it wants instead of the project's own.
type CallStart struct {
	Project string `json:"project"`
	Key     string `json:"key"`
	Agent   string `json:"agent"`
	Engine  string `json:"engine"`
	Model   string `json:"model"`
	// Origin is the page the call came from, as the browser said: set by the transport layer.
	Origin string `json:"-"`
}
