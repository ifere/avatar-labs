// Package projects holds the model of a project: an app that runs its calls through the gateway.
package projects

// Project is one app on the gateway (Emma, the portfolio, a demo) and how its calls run.
type Project struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Keys     []string `json:"keys,omitempty"`    // SHA-256 hex of each key it may use; empty: no key needed
	Origins  []string `json:"origins,omitempty"` // pages that may open its calls; empty: any
	Engine   string   `json:"engine,omitempty"`  // the voice engine its calls use unless they ask for another
	Agent    string   `json:"agent"`             // the agent its calls get
	Model    string   `json:"model,omitempty"`   // the language model, if not the agent's own
	Avatar   string   `json:"avatar,omitempty"`  // the avatar a call starts with; empty: voice only
	Branding Branding `json:"branding"`
	Quotas   Quotas   `json:"quotas"`
}

// Branding is what a page shows of the project.
type Branding struct {
	DisplayName string `json:"display_name"`
	Accent      string `json:"accent,omitempty"`
}

// Quotas cap what a project may use.
type Quotas struct {
	MaxConcurrent int     `json:"max_concurrent"` // calls at once; 0: no cap
	DailyMinutes  float64 `json:"daily_minutes"`  // call minutes a day; 0: no cap
}

// Public is what any page may read about a project: nothing secret.
func (p Project) Public() map[string]any {
	return map[string]any{
		"id": p.ID, "name": p.Name, "agent": p.Agent, "engine": p.Engine,
		"avatar": p.Avatar, "branding": p.Branding, "needs_key": len(p.Keys) > 0,
	}
}
