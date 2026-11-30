package calldelivery

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/gorilla/mux"
	"github.com/gorilla/websocket"

	apperrors "github.com/ifere/avatar-labs/config/errors"
	"github.com/ifere/avatar-labs/config/responses"
	models "github.com/ifere/avatar-labs/models/calls"
	"github.com/ifere/avatar-labs/pkg/calls/session"
)

// Call takes a page's socket and runs the call on it. The page's first message says which
// engine and model, so it is read before dialling and then replayed to the session.
func (c CallDelivery) Call(w http.ResponseWriter, r *http.Request) {
	page, err := c.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	page.SetReadDeadline(time.Now().Add(10 * time.Second))
	kind, first, err := page.ReadMessage()
	page.SetReadDeadline(time.Time{})
	var start models.CallStart
	if err != nil || kind != websocket.TextMessage || json.Unmarshal(first, &start) != nil {
		page.Close()
		return
	}
	err = c.callUseCase.Run(r.Context(), &replayed{Conn: page, first: first}, start)
	var refusal apperrors.Refusal
	switch {
	case errors.As(err, &refusal):
		data, _ := json.Marshal(map[string]any{"type": "error", "message": refusal.Message})
		page.WriteMessage(websocket.TextMessage, data)
		page.Close()
	case err != nil:
		page.Close()
	}
}

// replayed is the page's socket with its first message, already read, put back in front.
type replayed struct {
	*websocket.Conn
	first []byte
}

func (r *replayed) ReadMessage() (int, []byte, error) {
	if r.first != nil {
		first := r.first
		r.first = nil
		return websocket.TextMessage, first, nil
	}
	return r.Conn.ReadMessage()
}

func (c CallDelivery) find(w http.ResponseWriter, r *http.Request) *session.Session {
	s := c.callUseCase.Get(mux.Vars(r)["id"])
	if s == nil {
		responses.Error(w, http.StatusNotFound, "no such call")
	}
	return s
}

// AcceptVideo answers a page's WebRTC offer to receive the avatar's video.
func (c CallDelivery) AcceptVideo(w http.ResponseWriter, r *http.Request) {
	s := c.find(w, r)
	if s == nil {
		return
	}
	offer, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
	sdp, err := s.AcceptVideo(string(offer))
	if err != nil {
		responses.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	w.Header().Set("content-type", "application/sdp")
	io.WriteString(w, sdp)
}

// SetAvatar changes a call's avatar, as the person at the page asked.
func (c CallDelivery) SetAvatar(w http.ResponseWriter, r *http.Request) {
	s := c.find(w, r)
	if s == nil {
		return
	}
	var asked struct {
		Face string `json:"face"`
	}
	json.NewDecoder(r.Body).Decode(&asked)
	if err := s.SetAvatar(asked.Face); err != nil {
		responses.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	responses.JSON(w, http.StatusOK, map[string]any{"face": asked.Face})
}

// SimulateOutage stops a call's avatar video for a few seconds, to show the fallback to voice.
func (c CallDelivery) SimulateOutage(w http.ResponseWriter, r *http.Request) {
	s := c.find(w, r)
	if s == nil {
		return
	}
	var asked struct {
		Seconds float64 `json:"seconds"`
	}
	json.NewDecoder(r.Body).Decode(&asked)
	if asked.Seconds <= 0 || asked.Seconds > 60 {
		asked.Seconds = 5
	}
	if !s.SimulateOutage(time.Duration(asked.Seconds * float64(time.Second))) {
		responses.Error(w, http.StatusConflict, "no face is on that can be unplugged")
		return
	}
	responses.JSON(w, http.StatusOK, map[string]any{"unplugged_for": asked.Seconds})
}
