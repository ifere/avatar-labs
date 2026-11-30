// Command probe places one call on a voice engine with no page and no microphone, and prints
// what the engine says for a few seconds: the quickest way to see whether an engine answers.
//
//	LABS_ELEVENLABS_KEY=... LABS_ELEVENLABS_AGENT=... go run ./tools/probe elevenlabs [model]
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/ifere/avatar-labs/pkg/engines"
	enginerepo "github.com/ifere/avatar-labs/pkg/engines/repositories"
)

func main() {
	model := ""
	if len(os.Args) > 2 {
		model = os.Args[2]
	}
	var engine engines.EngineRepoI = &enginerepo.ThiboRepo{URL: os.Getenv("LABS_ENGINE"), Key: os.Getenv("LABS_ENGINE_KEY")}
	if len(os.Args) > 1 && os.Args[1] == "elevenlabs" {
		engine = &enginerepo.ElevenLabsRepo{Key: os.Getenv("LABS_ELEVENLABS_KEY"), Agents: map[string]string{"bebo": os.Getenv("LABS_ELEVENLABS_AGENT")}}
	}
	began := time.Now()
	connection, err := engine.Dial(context.Background(), engines.CallRequest{Agent: "bebo", Model: model})
	if err != nil {
		fmt.Println("could not dial:", err)
		os.Exit(1)
	}
	fmt.Printf("%5.2fs dialled %s\n", time.Since(began).Seconds(), engine.Name())
	start, _ := json.Marshal(map[string]any{"type": "start", "agent": "bebo", "variables": map[string]any{}})
	connection.WriteMessage(engines.Text, start)
	time.AfterFunc(8*time.Second, func() { connection.Close() })
	sound := 0
	for {
		kind, data, err := connection.ReadMessage()
		if err != nil {
			fmt.Printf("%5.2fs ended: %v (%.1f s of the agent's voice arrived)\n", time.Since(began).Seconds(), err, float64(sound)/2/engines.AgentRate)
			return
		}
		if kind == engines.Sound {
			sound += len(data) - 4
			continue
		}
		text := string(data)
		if len(text) > 220 {
			text = text[:220] + "…"
		}
		fmt.Printf("%5.2fs %s\n", time.Since(began).Seconds(), text)
	}
}
