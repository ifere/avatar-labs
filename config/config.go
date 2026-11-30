// Package config reads the gateway's settings from the environment.
package config

import (
	"os"
	"strings"
)

// Config is every LABS_* setting, with its default.
type Config struct {
	Addr       string // LABS_ADDR: where to listen
	Agent      string // LABS_AGENT: the agent a page gets unless it names one
	AvatarsDir string // LABS_FACES: the folder of loop avatars
	WebDir     string // LABS_WEB: the folder of the demo page
	Bench      bool   // LABS_BENCH=1: also offer each avatar from a slower, flakier stand-in provider
	Projects   string // LABS_PROJECTS: a JSON file of projects; the "default" project is always there

	ThiboURL    string   // LABS_ENGINE: where Thibo, the lab's own engine, is
	ThiboKey    string   // LABS_ENGINE_KEY: this gateway's key for it, if it asks for one
	ThiboModels []string // LABS_THIBO_MODELS: the models a call may ask it for

	ElevenLabsKey    string   // LABS_ELEVENLABS_KEY: adds ElevenLabs as a second engine
	ElevenLabsAgent  string   // LABS_ELEVENLABS_AGENT: the ElevenLabs agent that stands for Agent
	ElevenLabsModels []string // LABS_ELEVENLABS_MODELS: the models a call may ask it for
}

// Load reads the settings from the environment.
func Load() Config {
	return Config{
		Addr:       env("LABS_ADDR", "127.0.0.1:8090"),
		Agent:      env("LABS_AGENT", "bebo"),
		AvatarsDir: env("LABS_FACES", "assets/faces"),
		WebDir:     env("LABS_WEB", "web"),
		Bench:      os.Getenv("LABS_BENCH") == "1",
		Projects:   os.Getenv("LABS_PROJECTS"),

		ThiboURL:    env("LABS_ENGINE", "http://127.0.0.1:8787"),
		ThiboKey:    os.Getenv("LABS_ENGINE_KEY"),
		ThiboModels: List(env("LABS_THIBO_MODELS", "anthropic:claude-haiku-5-5,anthropic:claude-sonnet-5-5")),

		ElevenLabsKey:    os.Getenv("LABS_ELEVENLABS_KEY"),
		ElevenLabsAgent:  os.Getenv("LABS_ELEVENLABS_AGENT"),
		ElevenLabsModels: List(env("LABS_ELEVENLABS_MODELS", "gemini-2.5-flash,claude-haiku-4-5,gpt-4o")),
	}
}

func env(name, otherwise string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return otherwise
}

// List splits a comma-separated setting, dropping blanks.
func List(commas string) []string {
	var items []string
	for _, item := range strings.Split(commas, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}
