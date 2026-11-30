package engines

// EngineUseCaseI is the set of engines a call may choose from. Engines are registered when the
// gateway is wired (injection.go), so registering is not part of what callers may ask.
type EngineUseCaseI interface {
	Names() []string
	Get(name string) (EngineRepoI, error)
	Allows(engine EngineRepoI, model string) bool
}
