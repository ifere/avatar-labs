// Package mocks holds stand-ins for the gateway's interfaces, for tests.
package mocks

import (
	"context"
	"errors"
	"sync"

	"github.com/ifere/avatar-labs/pkg/engines"
)

// Line is one end of a call held in memory: what is written to it is kept, and reads wait for
// lines given with Say until it is closed.
type Line struct {
	mu       sync.Mutex
	Written  [][]byte
	incoming chan []byte
	closed   chan struct{}
	once     sync.Once
}

// NewLine makes a Line.
func NewLine() *Line { return &Line{incoming: make(chan []byte, 16), closed: make(chan struct{})} }

// Say queues a text message for the other side to read.
func (l *Line) Say(text string) { l.incoming <- []byte(text) }

func (l *Line) ReadMessage() (int, []byte, error) {
	select {
	case data := <-l.incoming:
		return engines.Text, data, nil
	case <-l.closed:
		return 0, nil, errors.New("closed")
	}
}

func (l *Line) WriteMessage(_ int, data []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.Written = append(l.Written, data)
	return nil
}

func (l *Line) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

// Engine is an engine that hands out the Line it was given, and records what it was asked.
type Engine struct {
	EngineName string
	Line       *Line
	Fails      bool

	mu    sync.Mutex
	Asked []engines.CallRequest
}

func (e *Engine) Name() string     { return e.EngineName }
func (e *Engine) Models() []string { return nil }

func (e *Engine) Dial(_ context.Context, request engines.CallRequest) (engines.EngineConnection, error) {
	e.mu.Lock()
	e.Asked = append(e.Asked, request)
	e.mu.Unlock()
	if e.Fails {
		return nil, errors.New("unreachable")
	}
	return e.Line, nil
}

var _ engines.EngineRepoI = (*Engine)(nil)

// Requests are the calls asked of the engine so far.
func (e *Engine) Requests() []engines.CallRequest {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]engines.CallRequest(nil), e.Asked...)
}
