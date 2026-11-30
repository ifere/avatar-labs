package engines

// EngineUseCaseI is the set of engines a call may choose from.
type EngineUseCaseI interface {
	Register(engine EngineRepoI)
	Names() []string
	Get(name string) (EngineRepoI, error)
	Allows(engine EngineRepoI, model string) bool
}
