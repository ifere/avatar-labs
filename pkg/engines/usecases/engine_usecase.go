// Package engineusecase is the registry of voice engines a call may be placed on.
package engineusecase

import (
	"fmt"
	"sort"

	"github.com/ifere/avatar-labs/pkg/engines"
)

// EngineUseCase is the engines a call may be placed on.
type EngineUseCase struct {
	engines map[string]engines.EngineRepoI
	first   string
}

// NewEngineUseCase makes an empty set of engines.
func NewEngineUseCase() *EngineUseCase {
	return &EngineUseCase{engines: map[string]engines.EngineRepoI{}}
}

// Register adds an engine. The first registered is the one a call gets unless it asks for another.
func (s *EngineUseCase) Register(engine engines.EngineRepoI) {
	if s.first == "" {
		s.first = engine.Name()
	}
	s.engines[engine.Name()] = engine
}

// Names are the engines, the default first.
func (s *EngineUseCase) Names() []string {
	names := make([]string, 0, len(s.engines))
	for name := range s.engines {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool { return names[i] == s.first || (names[j] != s.first && names[i] < names[j]) })
	return names
}

// Get is the engine of that name, or the default one for "".
func (s *EngineUseCase) Get(name string) (engines.EngineRepoI, error) {
	if name == "" {
		name = s.first
	}
	engine, known := s.engines[name]
	if !known {
		return nil, fmt.Errorf("there is no voice engine called %q", name)
	}
	return engine, nil
}

// Allows says whether an engine offers a model. "" is always allowed: it is the agent's own.
func (s *EngineUseCase) Allows(engine engines.EngineRepoI, model string) bool {
	if model == "" {
		return true
	}
	for _, offered := range engine.Models() {
		if offered == model {
			return true
		}
	}
	return false
}

var _ engines.EngineUseCaseI = (*EngineUseCase)(nil)
