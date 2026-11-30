# Avatar Labs

> The system design write-up: [docs/case-study.md](docs/case-study.md).

A gateway that gives a voice agent a face it can put on, change, and lose without the call
noticing.

The voice agent is the floor of every call, and it always works. It runs on a voice engine,
and the engine can be chosen: Thibo, the lab's own, or an ElevenLabs conversational agent,
each with a choice of language model. A face is something the agent wears over the voice. Faces come from providers, and
providers are late, stall and fail, so here the face is never in charge: the voice does not
wait on it, and when its video stops the call carries on by voice until it is back. That is the
"labs" part: any face can be tried, swapped for another in the middle of a call, or dropped,
and the agent and the product in front of it do not change.

```
page ── voice (one protocol, WebSocket) ──┐
  ▲                                       ▼              ┌── Thibo (the lab's own engine)
  └── face (WebRTC video) ◀── gateway (Go, Pion) ── voice ┤
                                   │                     └── ElevenLabs (a conversational agent)
                                   └── a face: a loop today, a provider's avatar tomorrow
```

## What it does

- **Passes a voice call straight through.** To the page the gateway is the engine, and to the
  engine it is the page. With no face on, it is the engine's voice call and nothing else.
- **Places the call on the voice engine the page asks for**, with the language model it asks
  for. Every engine is made to speak one protocol (Thibo's), so the page and the rest of the
  gateway do not know which is behind a call. ElevenLabs' events are translated as they pass:
  its sound is brought to the lab's rate, its replies are numbered, its interruptions become
  the lab's, and its tools are asked for and answered in each side's own words.
- **The agent changes its own face with a tool**, `set_face`, the way it changes its voice.
  "Show me your face", "switch to Sol" and "voice only" are things a caller says, and the agent
  does. The person at the page can choose too.
- **Shows the face over WebRTC** and watches that its video keeps arriving.
- **Falls back to voice and comes back.** No video for 0.4 s and the page is told the face is
  gone; it shows something of its own and the agent goes on talking. When video has arrived
  steadily for 0.6 s the face is shown again.
- **Routes each reply's voice to one place.** A face that only moves leaves the voice with the
  page. A face that speaks the voice itself (a hosted avatar, lip-synced) is given it instead,
  and if that face stalls mid-reply the page is handed the rest from the moment the face had
  reached: nothing is said twice and nothing is lost. The engine is told how much was heard
  either way, so an interrupted reply is remembered as far as it got.

## Where things are

The layout follows clean architecture, one folder per domain (`avatars`, `engines`, `calls`),
each with its interfaces at the top (`repository.go`, `usecases.go`) and the implementations
under `repositories/`, `usecases/` and `delivery/http/`. `injection.go` wires them together.

| | |
|---|---|
| `main.go`, `injection.go` | The server: settings, wiring each domain (repository → use case → delivery), the router, the rehearsal loop. |
| `config/` | `LABS_*` settings (`config.go`), JSON responses, typed errors. |
| `models/` | Plain structs: `ProviderStats` (a provider's record), `CallStart` (a call's first message). |
| `pkg/avatars/` | `AvatarStream` and `AvatarRepoI` (what an avatar provider is). `repositories/`: `LoopRepo`, the lab's stand-in avatars, and `SlowRepo`, a slower, flakier wrapper (`LABS_BENCH=1`). `usecases/`: `AvatarUseCase`, the provider pool (ranks providers by time to first frame, rests one that keeps failing, rehearses them) and `PooledStream` (fails over to the next provider when one is slow or fails). `delivery/http/`: `GET /v1/avatars`, `GET /v1/providers`. A new provider is one file in `repositories/`. |
| `pkg/engines/` | `EngineRepoI` and `EngineConnection` (what a voice engine is) and the protocol constants. `repositories/`: `ThiboRepo`, `ElevenLabsRepo` (translates ElevenLabs' events both ways). `usecases/`: `EngineUseCase`, the registry of engines. `delivery/http/`: `GET /v1/engines`. A new engine is one file in `repositories/`. |
| `pkg/projects/` | The apps that run calls through the gateway (Emma, a demo): agent, engine, model, avatar, branding, hashed keys, allowed pages, quotas. A JSON file (`LABS_PROJECTS`, see `projects.example.json`) plus a default project. |
| `pkg/calls/` | `routing/`: the rules as a small state machine with no sockets or timers (where a reply's voice goes, when an avatar is seen, what is handed back when it stalls). Read this first. `session/`: one conversation (proxy between page and engine, the `set_face` tool, the WebRTC video, the watch on it, the hand-back). `usecases/`: `CallUseCase` (places a call, keeps the live ones). `delivery/http/`: `/v1/call` and the controls on a live call. |
| `web` | A demo page: the engine's browser client for the voice, a video element for the face. |
| `tools` | Drawing and encoding the stand-in faces; the end-to-end check. |

## Running it

```sh
go build -o bin/labs .

# with a voice engine on this machine that asks for no key
LABS_ENGINE=http://127.0.0.1:8787 bin/labs

# with a hosted engine and this gateway's key for it
LABS_ENGINE=https://your-engine LABS_ENGINE_KEY=... bin/labs

# and ElevenLabs as a second engine
LABS_ELEVENLABS_KEY=... LABS_ELEVENLABS_AGENT=agent_... bin/labs
```

`tools/run-live.sh` does the last with keys read from Secret Manager as it starts.
`bin/probe` (from `tools/probe`) places one call on an engine with no page and prints what it
says: the quickest way to see whether an engine, or a model on it, answers.

Then open http://127.0.0.1:8090, start talking, and choose a face or ask for one. "Pull the
plug" stops the face's video for five seconds.

## Testing it

```sh
go test ./...                 # the rules, and whole calls between a fake page and a fake engine
ELECTRON=/path/to/electron tools/e2e/run.sh /tmp/labs   # a recorded visitor, a real browser, a real engine
```

The end-to-end check plays a recording into the demo page's microphone: the visitor asks a
question, asks for another face, keeps the agent talking while the face is unplugged, and asks
for voice only. It passes when the face was seen, the agent changed it by tool, the call fell
back to voice and went on talking, the face came back by itself, and the picture was steady.

Run on 29 November 2026 against the hosted engine, all seven checks passed: the face was seen
0.7 s after it was asked for, the fallback came 0.4 s after the video stopped, and the picture
held 24 to 26 frames a second.

## The two engines, and what does not carry across

| | Thibo | ElevenLabs |
|---|---|---|
| Protocol | The lab's own: passed through untouched | Translated both ways (`pkg/engines/repositories/elevenlabs_repo.go`) |
| Choosing the model | An override on the session; refused in words if the engine has no key for that provider; the agent's own model stays behind it as a fallback | An override at the start of the conversation, if the agent allows it |
| Tools | Declared by the page when the call starts, `set_face` among them | Set on the agent in ElevenLabs. `set_face` works only if the agent has a client tool of that name |
| What the caller has heard | Reported by the page (or by the gateway, for a face that speaks) | ElevenLabs keeps its own count; the reports are not passed on |

Checked on 29 November 2026. Thibo, hosted: its own model and another were both answered, a
model it has no key for was refused, and the end-to-end check passed with the second model.
ElevenLabs: the translator passes its tests against a stand-in for ElevenLabs' side, and the
real service accepted the connection and then closed it with "The AI agent you are trying to
reach is not available", for a new agent and an old one alike.
So no real conversation has been held through it.

## What is not here yet

- **A provider's face.** The only faces are the two loops (`ada`, `sol`): drawings that open
  and close their mouths while the agent is heard. They exist so the switching could be built
  and tested with no vendor and no key. The path for a face that carries sound is written and
  tested against a fake one; no hosted avatar has been attached to it.
- **Sound over WebRTC.** The voice travels as the engine sends it, over the WebSocket. A hosted
  avatar returns sound and picture together, and relaying that sound needs an audio track
  beside the video one.
- **Its own lock on the door.** The gateway holds the engine's key and lets any page that can
  reach it start a call. It listens on this machine only.
- **Latency of a spoken reply through a real face.** Not measured, because there is no real
  face to measure.
