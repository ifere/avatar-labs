// Package calls holds the models for a call through the gateway.
package calls

// CallStart is the page's first message: which agent, engine and model the call wants.
type CallStart struct {
	Agent  string `json:"agent"`
	Engine string `json:"engine"`
	Model  string `json:"model"`
}
