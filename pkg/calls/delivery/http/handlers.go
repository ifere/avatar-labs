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
	start.Origin = r.Header.Get("Origin")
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

// failed answers an error from the use case with the status it stands for.
func failed(w http.ResponseWriter, err error) {
	var notFound apperrors.NotFound
	var conflict apperrors.Conflict
	switch {
	case errors.As(err, &notFound):
		responses.Error(w, http.StatusNotFound, err.Error())
	case errors.As(err, &conflict):
		responses.Error(w, http.StatusConflict, err.Error())
	default:
		responses.Error(w, http.StatusBadRequest, err.Error())
	}
}

// AcceptVideo answers a page's WebRTC offer to receive the avatar's video.
func (c CallDelivery) AcceptVideo(w http.ResponseWriter, r *http.Request) {
	offer, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
	sdp, err := c.callUseCase.AcceptVideo(mux.Vars(r)["id"], string(offer))
	if err != nil {
		failed(w, err)
		return
	}
	w.Header().Set("content-type", "application/sdp")
	io.WriteString(w, sdp)
}

// SetAvatar changes a call's avatar, as the person at the page asked.
func (c CallDelivery) SetAvatar(w http.ResponseWriter, r *http.Request) {
	var asked struct {
		Face string `json:"face"`
	}
	json.NewDecoder(r.Body).Decode(&asked)
	if err := c.callUseCase.SetAvatar(mux.Vars(r)["id"], asked.Face); err != nil {
		failed(w, err)
		return
	}
	responses.JSON(w, http.StatusOK, map[string]any{"face": asked.Face})
}

// SimulateOutage stops a call's avatar video for a few seconds, to show the fallback to voice.
func (c CallDelivery) SimulateOutage(w http.ResponseWriter, r *http.Request) {
	var asked struct {
		Seconds float64 `json:"seconds"`
	}
	json.NewDecoder(r.Body).Decode(&asked)
	if asked.Seconds <= 0 || asked.Seconds > 60 {
		asked.Seconds = 5
	}
	if err := c.callUseCase.SimulateOutage(mux.Vars(r)["id"], time.Duration(asked.Seconds*float64(time.Second))); err != nil {
		failed(w, err)
		return
	}
	responses.JSON(w, http.StatusOK, map[string]any{"unplugged_for": asked.Seconds})
}
