package enginerepo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"github.com/ifere/avatar-labs/pkg/engines"
)

// ThiboRepo is the lab's own voice engine. Its protocol is the lab's, so its connection is its
// WebSocket and nothing is translated.
type ThiboRepo struct {
	URL    string   // where it is, as http(s)://
	Key    string   // this gateway's key for it; empty for one on this machine that asks for none
	Offers []string // the models a call may ask for
	Wake   time.Duration
}

func (t *ThiboRepo) Name() string     { return "thibo" }
func (t *ThiboRepo) Models() []string { return t.Offers }

// Dial opens a call. With a key it first asks for a session (agent and model) and is given a
// URL good for one call; without one it connects directly with the agent's own model.
func (t *ThiboRepo) Dial(ctx context.Context, asked engines.CallRequest) (engines.EngineConnection, error) {
	base := strings.TrimRight(t.URL, "/")
	if err := t.awake(ctx, base); err != nil {
		return nil, err
	}
	url := "ws" + strings.TrimPrefix(base, "http") + "/v1/call"
	if t.Key != "" {
		session := map[string]any{"agent": asked.Agent, "user": "avatar-labs"}
		if asked.Model != "" {
			session["overrides"] = map[string]any{"llm": asked.Model}
		}
		body, _ := json.Marshal(session)
		request, _ := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/sessions", bytes.NewReader(body))
		request.Header.Set("authorization", "Bearer "+t.Key)
		request.Header.Set("content-type", "application/json")
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			return nil, err
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("thibo refused a session (%d)", response.StatusCode)
		}
		var given struct {
			SignedURL string `json:"signed_url"`
		}
		if err := json.NewDecoder(response.Body).Decode(&given); err != nil {
			return nil, err
		}
		url = given.SignedURL
	}
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, url, nil)
	if err != nil {
		return nil, err
	}
	return conn, nil
}

// awake waits for an engine that sleeps when nobody is talking to it.
func (t *ThiboRepo) awake(ctx context.Context, base string) error {
	patience := t.Wake
	if patience == 0 {
		patience = 90 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	for {
		request, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/ready", nil)
		if response, err := http.DefaultClient.Do(request); err == nil {
			var ready struct {
				Ready bool `json:"ready"`
			}
			json.NewDecoder(response.Body).Decode(&ready)
			response.Body.Close()
			if ready.Ready {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return errors.New("thibo did not wake")
		case <-time.After(time.Second):
		}
	}
}
