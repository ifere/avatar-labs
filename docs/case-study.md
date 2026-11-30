# Avatar Labs: a system design case study

*Immanuel Ifere, November 2026. Go, Pion WebRTC, clean architecture.*

## 1. The problem

Talking AI products increasingly want a **face**: a video avatar that speaks the agent's words.
Every avatar provider (D-ID, HeyGen, Anam, Simli…) sells one, and every one of them is slower to
start than a voice, stalls under load, and fails outright some of the time. Products that wire an
avatar straight into the conversation inherit all of that: when the face fails, the conversation
fails.

Avatar Labs inverts the dependency. **The voice is the spine; the face is a layer.** A conversation
runs on a voice engine and always works; an avatar is something the agent *wears*, can change
mid-call, and can lose without the person noticing more than the picture going away. When the video
comes back, the face comes back.

It is also built to serve more than one product. The first is Emma, a voice
companion; others are my own sites and tools.

## 2. Requirements

**Functional**

- A browser page holds one voice call with an agent, through the gateway, on a chosen voice
  engine (Thibo, my own, or ElevenLabs) and language model.
- The agent can put on, change and take off an avatar during the call: by a tool it calls itself
  (`set_face`), or by the person at the page.
- If the avatar's video stops, the call carries on by voice, and the reply in progress is handed
  back to the page from the point the avatar had reached: nothing said twice, nothing lost.
- Several providers may offer the same avatar; the gateway picks the one expected to show it
  soonest and stops using one that keeps failing.
- Each product (a **project**) has its own agent, engine, model, avatar, branding, keys, allowed
  pages and quotas.

**Non-functional**

| Concern | Target | Measured (where measured) |
|---|---|---|
| Voice never waits on the face | A stalled avatar does not delay the next word | By design: voice goes to the page unless the avatar is alive when a reply starts |
| Fallback speed | The page knows the face is gone within half a second | Stall declared after **0.4 s** without video; measured fallback 0.4 s after the video stopped (29 Nov 2026, live engine) |
| Recovery | The face returns only once its video is steady | **0.6 s** of steady video |
| Time to face | Under a second where the provider allows | Loop provider: face seen **0.7 s** after it was asked for; pool records 41–42 ms (loop) vs 941–942 ms (deliberately slowed provider) |
| Video | Smooth | 24–26 fps drawn by the page (29 Nov 2026) |
| Voice latency | Set by the engine, not added to by the gateway | The gateway is a pass-through; Thibo's own replies measured 2.0–3.0 s median voice-to-voice on real calls (its records) |

## 3. Architecture

```mermaid
flowchart LR
  P[Page<br/>browser client] -- "voice: WebSocket<br/>(Thibo protocol)" --> G
  G -- "video: WebRTC (Pion)" --> P
  subgraph G[Avatar Labs gateway, Go]
    D[delivery/http<br/>call socket, controls, projects] --> CU[CallUseCase]
    CU --> PU[ProjectUseCase<br/>authorise, quotas]
    CU --> EU[EngineUseCase]
    CU --> S[Session<br/>mediator per call]
    S --> R[routing.Router<br/>state machine]
    S --> AU[AvatarUseCase<br/>provider pool]
  end
  EU --> T[Thibo engine]
  EU --> E[ElevenLabs agent<br/>translated by an adapter]
  AU --> L[Loop provider]
  AU --> X[D-ID / Anam / … next]
```

The code follows the layout of an earlier Go backend of mine: per domain, a `repository.go`
interface (where things come from), a `usecases.go` interface (what the system does), `usecases/`
and `repositories/` implementations, `delivery/http/` handlers with `Start(router)`, `models/`, and
one `injection.go` that wires repository → use case → delivery.

| Domain | Repository (outside world) | Use case (rules) | Delivery |
|---|---|---|---|
| `pkg/avatars` | `LoopRepo`, `SlowRepo`; providers next | `AvatarUseCase`: the pool, `PooledStream` failover, rehearsals | `/v1/avatars`, `/v1/providers` |
| `pkg/engines` | `ThiboRepo`, `ElevenLabsRepo` | `EngineUseCase`: which engine, which models | `/v1/engines` |
| `pkg/projects` | `FileRepo` (JSON file + default project) | `ProjectUseCase`: keys, origins, quotas | `/v1/projects/{id}` |
| `pkg/calls` | (uses the others) | `CallUseCase`, `session.Session`, `routing.Router` | `/v1/call`, `/v1/calls/{id}/…` |
| `pkg/health` | | | `/health` |

## 4. One call, step by step

1. The page opens `/v1/call` and sends its first message: project, agent, engine, model, the
   page's tools.
2. `CallUseCase` authorises the project (key hash, page origin), takes a quota slot, chooses the
   engine and model (the page's, or the project's), and dials the engine.
3. The page's first message is rewritten on its way to the engine: the agent is the project's, the
   project key is dropped. A page cannot reach another project's agent.
4. `Session` joins the two ends. It adds `set_face` to the page's tools and answers it itself.
5. The page offers WebRTC; the session answers with a video track (`AcceptVideo`).
6. The agent calls `set_face`; `AvatarUseCase.NewStream` picks a provider (fastest expected first),
   which is on trial until its first frame. No frame within its patience, and the next provider is
   tried; the failure is recorded.
7. For each reply, `routing.Router` decides where the voice goes: to the avatar if it lip-syncs and
   is alive when the reply starts, otherwise to the page.
8. A watchdog checks for video every 100 ms. 0.4 s without it and the router hands the rest of the
   reply back to the page; the page shows its own picture. 0.6 s of steady video and the face is
   back.
9. Either end hangs up; the quota slot is released with the minutes used.

## 5. Patterns, and why each

| Pattern | Where | Why |
|---|---|---|
| Strategy | `AvatarRepoI`, `EngineRepoI` | Swap a provider or an engine without touching calls |
| Adapter | `ElevenLabsRepo` | ElevenLabs' events are translated into the gateway's one protocol (sound resampled, replies numbered, tools mapped) |
| Factory | `AvatarRepoI.NewStream` | Every call needs a fresh stream |
| Proxy / Decorator | `PooledStream`, `SlowRepo` | Failover and fault injection wrap a provider; callers cannot tell |
| Circuit breaker | `AvatarUseCase` | Two failures in a row and a provider rests for 20 s, then is tried again (by a rehearsal, not a caller) |
| Least-latency choice | `AvatarUseCase.Candidates` | Rank by median time to face plus a penalty for recent stalls |
| State machine | `routing.Router` | A handful of states, pure logic, no sockets or timers: every rule is a unit test |
| Mediator | `session.Session` | Page, engine and avatar never talk to each other directly |
| Null object | "no face" | Voice only is a normal state, not a special case |
| Dependency injection | `injection.go` | Each piece made once and passed down: the Go answer to singletons |

## 6. Trade-offs and alternatives considered

- **Voice over WebSocket, video over WebRTC.** Two transports is more moving parts than one. But
  the voice protocol is the engine's own (so the gateway is a pass-through and adds no latency), and
  video needs WebRTC's congestion control. Audio over WebRTC is planned for phones, where it helps
  echo cancellation.
- **Gateway in Go, engine in Python.** The speech models live in Python; the concurrency (many
  sockets, timers, a video pump per call) is where Go earns its place. The boundary is one protocol.
- **One gateway for every product vs one per product.** Both: one codebase, two deployments.
  Shared for my own products; dedicated where a product's conversations must never touch
  shared infrastructure.
- **Ranking by measured time to face** rather than round-robin: the person waiting is the metric.
  Rehearsals (an avatar opened with nobody watching) keep the records fresh between calls.
- **Projects in a JSON file** rather than a database: a handful of projects, changed rarely, kept
  with the deployment. The interface (`ProjectRepoI`) lets a database replace it.

## 7. Scaling and multi-tenancy

- **Per project:** keys (stored as SHA-256), allowed pages, agent/engine/model/avatar, branding, and
  quotas (calls at once, minutes a day). Quotas are kept in memory per instance; with more than one
  instance they move to a shared store (the next step when needed).
- **Horizontal:** calls are independent; the only shared state is the pool's provider records and
  quotas. Instances can run behind a load balancer with sticky sessions for a call's WebRTC.
- **Dedicated deployments**: the same binary with its own projects file, its own Thibo,
  transcripts off, and only approved providers.

## 8. Observability

Today: structured logs (`log/slog`) for every call placed, ended, refused and every avatar change,
fallback and rehearsal; `/v1/providers` exposes each provider's state, p50 and p95 time to face,
stalls and failures; `/health` the live calls. The end-to-end check (`tools/e2e`) records what the
page reports, frame by frame. Next: per-project metrics (calls, minutes, time to face, fallbacks)
exported to a dashboard, and call IDs carried into the engine's records so one call can be followed
across both.

## 9. What is not built yet

- A real avatar provider (D-ID first; Anam, HeyGen, Simli after). Only the loop stand-in exists; the
  path where an avatar carries the sound itself is tested only against a fake.
- Audio over WebRTC; a TypeScript client package for web and Capacitor.
- Shared quota storage for more than one instance; per-project metrics.
- Auth for the admin side (there is no admin side yet).

## 10. Emma, the first product on it

Emma runs as project `emma` (agent `emma` on Thibo). Its conversation design is data, compiled into
the tools the page declares, so Emma can move the page by voice. The video head is the next layer.
