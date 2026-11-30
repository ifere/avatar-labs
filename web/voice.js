// Bebo's browser client. One file, no dependencies.
//
//   import { Conversation } from "/static/bebo.js";
//   const call = await Conversation.startSession({
//     agent: "bebo",
//     dynamicVariables: { caller: "Ada" },
//     clientTools: {
//       // A tool is declared once, here, with what the model needs to know and what the page does.
//       show_plan: {
//         description: "Put a pricing plan on the screen while you talk about it.",
//         parameters: { type: "object", properties: { plan: { type: "string" } }, required: ["plan"] },
//         kind: "show",                       // "look" | "show" | "act": see below
//         handler: ({ plan }) => { openPlan(plan); },
//       },
//       open_page: async ({ path }) => { location.hash = path; return "opened"; },  // or just a function
//     },
//     onMessage: ({ source, message }) => console.log(source, message),
//     onModeChange: ({ mode }) => console.log(mode),            // "speaking" | "listening"
//   });
//
// From another site, an app's server asks Bebo for a session with its API key (POST /v1/sessions)
// and hands its page the signed URL that comes back. The page needs nothing else:
//
//   import { Conversation } from "https://your-bebo-host/static/bebo.js";
//   const call = await Conversation.startSession({ signedUrl, clientTools, dynamicVariables });
//   (signedUrl may also be a function that returns one, or a promise of one.)
//
//   If Bebo hears itself on loudspeakers, start the session with `echoLoopback: true` (see
//   _throughTheBrowsersEar below): its voice is then played the way a call's is, which is the
//   audio a browser's echo canceller is built to remove.
//
//   call.sendUserMessage("typed instead of spoken");
//   call.sendContextualUpdate("the user opened the pricing page", { id: "page" });
//   call.sendUserActivity();              // they are typing: don't ask if they are still there
//   await call.endSession();
//
// The surface follows @elevenlabs/client on purpose (startSession, clientTools, dynamicVariables,
// overrides, sendUserMessage, sendContextualUpdate, getInputVolume, ...), so an app written for
// ElevenLabs Agents can switch by changing an import. Bebo adds onConnecting ("microphone", then
// "line"), onState, onTranscript, onMetrics,
// onToolCall, onToolResult and onToolStatus (every tool starting and finishing, wherever it runs:
// in this page, on the server, at a webhook or an MCP server).
//
// A tool's kind tells Bebo when it may run:
//   look  it only reads (what is on screen, what is in a form). Bebo may ask while it is still
//         deciding whether you have finished speaking, so the answer costs no extra wait.
//   show  it changes only what you see. Bebo does not wait for it, and this client holds it until
//         the words it goes with are being heard: a card appears as Bebo says "here it is", not
//         two seconds before. If you interrupt first, it is never shown.
//   act   it changes something (the default). It runs only once the turn is Bebo's, and Bebo
//         waits for what it returns.
//
// A tool can also say how it should feel while it runs (the options ElevenLabs Agents give a tool,
// under plainer names; the server's tools.py explains each):
//   when: "now" | "after_speech" | "background"    speech: "auto" | "always" | "never"
//   say: "One moment."    sound: "typing"    interruptible: false    errors: "tell" | "hide"
//   timeout: 20    keep: ["status"]    assign: { order_status: "status" }
//   tell_page: ["result"]    (those parts of the result arrive in onToolStatus, as `result`)
// and a parameter written as { variable: "caller" } or { const: "web" } is filled in by the server
// and never shown to the model.

// Why the server would not take a call, in words a caller can be shown.
const REFUSALS = {
  4401: "This call's link is not valid, or has already been used.",
  4403: "This page is not allowed to open this call.",
  4404: "That agent is not available right now.",
  4429: "Every line is busy. Try again in a moment.",
  4503: "Bebo is still waking up. Try again in a moment.",
};

const MIC_RATE = 16000;
const VOICE_RATE = 24000;

// Both worklets run on the audio thread. They are inlined so the client stays a single file.
const WORKLETS = `
class BeboCapture extends AudioWorkletProcessor {
  constructor() { super(); this.frame = new Int16Array(512); this.filled = 0; }
  process(inputs) {
    const input = inputs[0][0];
    if (!input) return true;
    for (let i = 0; i < input.length; i++) {
      const s = Math.max(-1, Math.min(1, input[i]));
      this.frame[this.filled++] = s < 0 ? s * 32768 : s * 32767;
      if (this.filled === 512) { this.port.postMessage(this.frame.buffer.slice(0)); this.filled = 0; }
    }
    return true;
  }
}
registerProcessor("bebo-capture", BeboCapture);

// Plays queued audio and reports, per reply, how much has actually been heard. That report is
// what lets the server cut its memory of an interrupted reply back to the words that were played.
class BeboPlayback extends AudioWorkletProcessor {
  constructor() {
    super();
    this.queue = []; this.reply = 0; this.played = 0; this.unreported = 0; this.ended = 0; this.doneSent = 0;
    this.underruns = 0; this.gap = 0; this.starved = false;
    this.cues = [];   // places in a reply's audio where the page has something to do
    this.port.onmessage = ({ data }) => {
      if (data.type === "audio") this.queue.push({ id: data.id, samples: new Float32Array(data.samples), at: 0 });
      else if (data.type === "clear") { this.queue = []; this.cues = []; this.report(true); }
      else if (data.type === "end") this.ended = data.id;
      else if (data.type === "cue") this.cues.push({ id: data.id, sample: Math.round(data.at * sampleRate) });
    };
  }
  // Report at once when playback reaches a cue, so what is shown lands within a few milliseconds
  // of its words and not at the next tenth-of-a-second report.
  reachedCue() {
    const before = this.cues.length;
    this.cues = this.cues.filter((cue) => cue.id > this.reply || (cue.id === this.reply && cue.sample > this.played));
    return this.cues.length < before;
  }
  report(force) {
    if (this.reply && (force || this.unreported >= sampleRate / 10)) {
      this.port.postMessage({ type: "played", id: this.reply, seconds: this.played / sampleRate, underruns: this.underruns, gap: this.gap / sampleRate });
      this.unreported = 0;
    }
  }
  process(_inputs, outputs) {
    const out = outputs[0][0];
    let i = 0;
    while (i < out.length && this.queue.length) {
      const chunk = this.queue[0];
      if (chunk.id !== this.reply) {
        this.report(true);
        this.reply = chunk.id; this.played = 0; this.underruns = 0; this.gap = 0;
        this.port.postMessage({ type: "started", id: chunk.id, seconds: 0, underruns: 0 });
      }
      this.starved = false;
      const n = Math.min(out.length - i, chunk.samples.length - chunk.at);
      out.set(chunk.samples.subarray(chunk.at, chunk.at + n), i);
      chunk.at += n; i += n; this.played += n; this.unreported += n;
      if (chunk.at >= chunk.samples.length) this.queue.shift();
    }
    this.report(this.cues.length > 0 && this.reachedCue());
    const finished = this.ended === this.reply;
    // Out of audio before the reply is over: the listener hears a gap. Count each one once, and
    // how long they last: a breath between two phrases is nothing, a second is a stalled reply.
    if (i < out.length && this.reply && !finished && this.played > 0) {
      this.gap += out.length - i;
      if (!this.starved) { this.starved = true; this.underruns++; }
    }
    if (!this.queue.length && this.reply && finished && this.doneSent !== this.reply) {
      this.doneSent = this.reply;
      this.port.postMessage({ type: "done", id: this.reply, seconds: this.played / sampleRate, underruns: this.underruns, gap: this.gap / sampleRate });
    }
    return true;
  }
}
registerProcessor("bebo-playback", BeboPlayback);
`;

export class Conversation {
  static async startSession(options = {}) {
    const conversation = new Conversation(options);
    await conversation._start();
    return conversation;
  }

  constructor(options) {
    this.options = options;
    this.status = "disconnected";
    this.mode = "listening";
    this.sessionId = null;
    this._captions = [];        // phrases waiting for their audio to start playing
    this._cues = [];            // shows waiting for their place in the speech
    this._heard = { id: 0, seconds: 0, done: false };  // how far playback has got
    this._received = {};        // reply id -> samples received so far
    this._clearedThrough = 0;   // audio for replies up to this id is stale
    this._volume = 1;
    this._running = new Map();  // tools under way right now, by call id
    this.tools = [];            // every tool this call's agent has, as the server lists them
  }

  // -- public surface ---------------------------------------------------------------------

  getId() { return this.sessionId; }
  sendUserMessage(text) { this._send({ type: "user_message", text }); }
  // A note with an id replaces the last note sent with that id ("the user is on the pricing page").
  sendContextualUpdate(text, { id } = {}) { this._send({ type: "context", text, id }); }
  // The caller is doing something (typing, clicking): Bebo will not ask if they are still there.
  sendUserActivity() {
    const now = Date.now();
    if (now - (this._activeAt ?? 0) > 1000) { this._activeAt = now; this._send({ type: "activity" }); }
  }
  sendFeedback(like) { this._send({ type: "feedback", score: like ? "like" : "dislike" }); }
  setVoice(voice) { this._send({ type: "voice", voice }); }
  // How the agent carries itself: "natural", "playful", "serious", "calm" or "brisk".
  setManner(manner) { this._send({ type: "manner", manner }); }
  // Turn the agent's personality dials, where its owner allows it: { tone, traits, register }.
  setPersonality(dials) { this._send({ type: "personality", dials }); }
  // Send a message of the page's own to whatever it is talking to (see onOther).
  sendOther(message) { this._send(message); }
  setMicMuted(muted) { this._mic?.getAudioTracks().forEach((track) => { track.enabled = !muted; }); }
  setVolume({ volume }) { this._volume = volume; if (this._gain) this._gain.gain.value = volume; }
  getInputVolume() { return level(this._inputAnalyser); }
  getOutputVolume() { return level(this._outputAnalyser); }
  getInputByteFrequencyData() { return spectrum(this._inputAnalyser); }
  getOutputByteFrequencyData() { return spectrum(this._outputAnalyser); }

  async endSession() {
    if (this.status === "disconnected") return;
    this._setStatus("disconnecting");
    this._send({ type: "hangup" });
    this._teardown("user");
  }

  // -- connection -------------------------------------------------------------------------

  async _start() {
    const o = this.options;
    this._setStatus("connecting");
    const textOnly = Boolean(o.textOnly ?? o.overrides?.conversation?.textOnly);
    try {
      if (!textOnly) {
        // Created before any await so the browser ties them to the click that started the call.
        o.onConnecting?.("microphone");
        this._captureContext = new AudioContext({ sampleRate: MIC_RATE });
        this._playContext = new AudioContext({ sampleRate: VOICE_RATE });
        this._mic = await navigator.mediaDevices.getUserMedia({
          audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true, channelCount: 1 },
        });
        await this._buildAudioGraph();
      }
      // A signed URL already says which agent and for whom; otherwise an invite buys a ticket.
      o.onConnecting?.("line");
      // The signed URL may be a function or a promise: asked for here, after the microphone,
      // so a page need not wait on its server before the click's audio contexts are made.
      const signedUrl = await (typeof o.signedUrl === "function" ? o.signedUrl() : o.signedUrl);
      const base = signedUrl ?? o.url ?? `${location.protocol === "https:" ? "wss" : "ws"}://${location.host}/v1/call`;
      const ticket = signedUrl ? undefined : o.ticket ?? (await this._ticket(base, o));
      await this._connect(base, {
        type: "start",
        agent: o.agent ?? "bebo",
        ticket,
        variables: o.dynamicVariables ?? o.variables ?? {},
        overrides: { voice: o.overrides?.tts?.voiceId ?? o.overrides?.voice },
        client_tools: [...this._declaredTools(), ...(o.clientToolSpecs ?? [])],
        text_only: textOnly,
        ...(o.start ?? {}),   // anything more a gateway in front of the engine asks for at the start
      });
    } catch (error) {
      this._teardown("error");
      o.onError?.(String(error?.message ?? error));
      throw error;
    }
  }

  async _ticket(base, o) {
    const http = base.replace(/^ws/, "http").replace(/\/v1\/call$/, "/v1/calls");
    const response = await fetch(http, {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ agent: o.agent ?? "bebo", invite: o.invite ?? "" }),
    });
    if (!response.ok) throw new Error((await response.json().catch(() => ({}))).detail ?? `call refused (${response.status})`);
    return (await response.json()).ticket;
  }

  _connect(url, start) {
    return new Promise((resolve, reject) => {
      const socket = (this._socket = new WebSocket(url));
      socket.binaryType = "arraybuffer";
      socket.onopen = () => socket.send(JSON.stringify(start));
      socket.onerror = () => reject(new Error("could not reach Bebo"));
      socket.onclose = (event) => { reject(new Error(REFUSALS[event.code] ?? `call closed (${event.code})`)); this._teardown(event.reason || "closed"); };
      socket.onmessage = (event) => {
        if (typeof event.data !== "string") return this._onAudio(event.data);
        const message = JSON.parse(event.data);
        if (message.type === "ready") {
          this.sessionId = message.session; this.engines = message.engines; this.tools = message.tools ?? [];
          this.manner = message.manner; this.manners = message.manners ?? [];
          // What the device adds between "audio arrived" and "audio heard": part of the latency a caller feels.
          const latency = this._playContext ? (this._playContext.outputLatency || this._playContext.baseLatency || 0) : 0;
          this._send({ type: "client", output_latency_ms: Math.round(latency * 1000), user_agent: navigator.userAgent });
          this._setStatus("connected"); resolve();
        }
        this._onMessage(message);
      };
    });
  }

  async _buildAudioGraph() {
    const module = URL.createObjectURL(new Blob([WORKLETS], { type: "application/javascript" }));
    await Promise.all([this._captureContext.audioWorklet.addModule(module), this._playContext.audioWorklet.addModule(module)]);
    URL.revokeObjectURL(module);

    const source = this._captureContext.createMediaStreamSource(this._mic);
    const capture = new AudioWorkletNode(this._captureContext, "bebo-capture");
    capture.port.onmessage = ({ data }) => { if (this._socket?.readyState === WebSocket.OPEN) this._socket.send(data); };
    const silent = this._captureContext.createGain();
    silent.gain.value = 0; // the node must reach a destination to be processed; it must not be heard
    this._inputAnalyser = this._captureContext.createAnalyser();
    source.connect(this._inputAnalyser);
    source.connect(capture).connect(silent).connect(this._captureContext.destination);

    this._player = new AudioWorkletNode(this._playContext, "bebo-playback");
    this._player.port.onmessage = ({ data }) => this._onPlayback(data);
    this._gain = this._playContext.createGain();
    this._gain.gain.value = this._volume;
    this._outputAnalyser = this._playContext.createAnalyser();
    this._player.connect(this._gain).connect(this._outputAnalyser);
    this._out = this._playContext.destination;   // where everything the caller hears is sent
    if (this.options.echoLoopback) this._out = await this._throughTheBrowsersEar();
    this._outputAnalyser.connect(this._out);
    await Promise.all([this._captureContext.resume(), this._playContext.resume()]);
  }

  // A browser's echo canceller removes from the microphone what the browser knows it is playing.
  // Some only count audio that arrived the way a phone call's does (a WebRTC track played by an
  // <audio> element) and not sound made with Web Audio, so on loudspeakers the agent hears
  // itself. This sends Bebo's voice out of the page and back in over a WebRTC connection to
  // itself, so it is played as a call's audio would be. Off unless `echoLoopback` is set; if
  // the loop does not come up within two seconds the voice is played the plain way.
  async _throughTheBrowsersEar() {
    const context = this._playContext;
    try {
      const outgoing = context.createMediaStreamDestination();
      const [sender, receiver] = [new RTCPeerConnection(), new RTCPeerConnection()];
      this._loop = { sender, receiver, element: new Audio() };
      sender.onicecandidate = ({ candidate }) => candidate && receiver.addIceCandidate(candidate);
      receiver.onicecandidate = ({ candidate }) => candidate && sender.addIceCandidate(candidate);
      const arrived = new Promise((resolve, reject) => {
        receiver.ontrack = ({ streams }) => resolve(streams[0]);
        setTimeout(() => reject(new Error("the loopback did not connect")), 2000);
      });
      for (const track of outgoing.stream.getAudioTracks()) sender.addTrack(track, outgoing.stream);
      await sender.setLocalDescription(await sender.createOffer());
      await receiver.setRemoteDescription(sender.localDescription);
      await receiver.setLocalDescription(await receiver.createAnswer());
      await sender.setRemoteDescription(receiver.localDescription);
      this._loop.element.srcObject = await arrived;
      await this._loop.element.play();
      return outgoing;
    } catch (error) {
      this.options.onError?.(`Echo loopback unavailable (${error.message}); playing normally.`);
      this._closeLoop();
      return context.destination;
    }
  }

  _closeLoop() {
    if (!this._loop) return;
    this._loop.element.pause();
    this._loop.element.srcObject = null;
    this._loop.sender.close();
    this._loop.receiver.close();
    this._loop = null;
  }

  // -- messages from the server -----------------------------------------------------------

  _onAudio(buffer) {
    const id = new DataView(buffer).getUint32(0, true);
    if (id <= this._clearedThrough || !this._player) return;
    const pcm = new Int16Array(buffer, 4);
    const samples = new Float32Array(pcm.length);
    for (let i = 0; i < pcm.length; i++) samples[i] = pcm[i] / 32768;
    this._received[id] = (this._received[id] ?? 0) + samples.length;
    this._player.port.postMessage({ type: "audio", id, samples: samples.buffer }, [samples.buffer]);
    this._setMode("speaking");
  }

  _onMessage(message) {
    const o = this.options;
    switch (message.type) {
      case "state": o.onState?.(message.phase); break;
      case "transcript":
        o.onTranscript?.(message);
        if (message.final) o.onMessage?.({ source: "user", message: message.text });
        break;
      case "reply":
        // Show each phrase when its audio starts, not when it arrives: the voice is made faster
        // than it is spoken, and captions should match what is being heard.
        if (this._player) this._captions.push({ id: message.id, text: message.text, at: (this._received[message.id] ?? 0) / VOICE_RATE });
        else o.onMessage?.({ source: "ai", message: message.text, id: message.id });
        break;
      case "reply_end":
        if (this._player) this._player.port.postMessage({ type: "end", id: message.id });
        else this._send({ type: "playback", id: message.id, seconds: 0, done: true });
        // A reply with no audio (it only showed something) will never play to a cue: do it now.
        if (!this._received[message.id]) this._runCues(message.id);
        break;
      case "clear":
        this._clearedThrough = Math.max(this._clearedThrough, message.id);
        this._captions = this._captions.filter((caption) => caption.id > message.id);
        this._dropCues(message.id);
        this._player?.port.postMessage({ type: "clear" });
        this._duck(false);
        this._toolSound(false);
        this._send({ type: "cleared", id: message.id });
        this._setMode("listening");
        o.onInterruption?.({ id: message.id });
        break;
      case "duck": this._duck(message.on); o.onDuck?.(message); break;
      case "ping": this._send({ type: "pong", n: message.n }); break;
      case "tool_call":
        // A show comes with its place in a reply's audio; anything else is wanted now.
        if (message.reply != null && this._player) {
          this._cues.push(message);
          this._player.port.postMessage({ type: "cue", id: message.reply, at: message.at });
          this._runCues();
        } else this._runTool(message);
        break;
      case "tool": this._onToolState(message); break;
      case "voice": o.onVoice?.({ voice: message.voice }); break;
      case "manner": o.onManner?.({ manner: message.manner }); break;
      case "metrics": o.onMetrics?.(message.turn, { issues: message.issues, call: message.call }); break;
      case "error": o.onError?.(message.message); break;
      case "bye": this._teardown(message.reason); break;
      // Anything else is not the engine's: a gateway in front of it may add messages of its
      // own (which face is on, say), and the page is handed them as they are.
      default: o.onOther?.(message);
    }
  }

  _onPlayback(report) {
    this._send({
      type: "playback", id: report.id, seconds: report.seconds, underruns: report.underruns, gap: report.gap ?? 0,
      started: report.type === "started", done: report.type === "done",
    });
    while (this._captions.length && this._captions[0].id <= report.id && (this._captions[0].id < report.id || this._captions[0].at <= report.seconds)) {
      const caption = this._captions.shift();
      this.options.onMessage?.({ source: "ai", message: caption.text, id: caption.id });
    }
    this._heard = { id: report.id, seconds: report.seconds, done: report.type === "done" };
    this._runCues();
    if (report.type === "done") this._setMode("listening");
  }

  // -- tools ------------------------------------------------------------------------------

  // The tools this page declared in full (description and all), in the form the server expects.
  _declaredTools() {
    return Object.entries(this.options.clientTools ?? {})
      .filter(([, tool]) => typeof tool === "object" && tool.description)
      .map(([name, { handler, ...declared }]) => ({ name, ...declared }));
  }

  // A tool has started or finished, wherever it runs. The page is told, and a tool that asked
  // for a sound gets one while it works: silence on a call sounds like a dropped line.
  _onToolState(message) {
    if (message.state === "started") {
      this._running.set(message.id, message);
      // A tool that answers at once needs no sound; one still going after a moment does.
      if (message.sound) setTimeout(() => { if (this._running.has(message.id)) this._toolSound(true); }, 300);
    } else {
      this._running.delete(message.id);
      if (![...this._running.values()].some((tool) => tool.sound)) this._toolSound(false);
    }
    this.options.onToolStatus?.(message);
  }

  // Soft, irregular ticks, like someone typing. Made here and not downloaded, and kept quiet:
  // it shares a speaker with a microphone that is listening for the caller.
  _toolSound(on) {
    const context = this._playContext;
    if (!context) return;
    if (!on) {
      if (this._ticking) { clearInterval(this._ticking.timer); this._ticking.out.disconnect(); this._ticking = null; }
      return;
    }
    if (this._ticking) return;
    const out = context.createGain();
    out.gain.value = 0.04 * this._volume;
    out.connect(this._out ?? context.destination);
    const tick = () => {
      const now = context.currentTime;
      const tone = context.createOscillator();
      const shape = context.createGain();
      tone.type = "triangle";
      tone.frequency.value = 1300 + Math.random() * 600;
      shape.gain.setValueAtTime(0.0001, now);
      shape.gain.exponentialRampToValueAtTime(1, now + 0.004);
      shape.gain.exponentialRampToValueAtTime(0.0001, now + 0.05);
      tone.connect(shape).connect(out);
      tone.start(now);
      tone.stop(now + 0.06);
    };
    this._ticking = { out, timer: setInterval(() => { if (Math.random() < 0.75) tick(); }, 130) };
  }

  // Carry out every show whose moment has come: playback of its reply has reached its place.
  // Given a reply id, carry out that reply's shows whatever the playhead says.
  _runCues(finishedReply) {
    const heard = this._heard;
    const due = (cue) => cue.reply === finishedReply || cue.reply < heard.id
      || (cue.reply === heard.id && (heard.done || heard.seconds >= cue.at));
    for (const cue of this._cues.filter(due)) {
      const offset = cue.reply === heard.id ? Math.max(0, heard.seconds - cue.at) : 0;
      this._runTool(cue, { offset: Math.round(offset * 1000) / 1000 });
    }
    this._cues = this._cues.filter((cue) => !due(cue));
  }

  // The caller talked over a reply: whatever it had not yet shown is not shown.
  _dropCues(throughReply) {
    for (const cue of this._cues.filter((cue) => cue.reply <= throughReply)) {
      this._send({ type: "tool_result", id: cue.id, result: "not shown", skipped: true });
      this.options.onToolResult?.({ name: cue.name, skipped: true });
    }
    this._cues = this._cues.filter((cue) => cue.reply > throughReply);
  }

  async _runTool({ id, name, arguments: args }, report = {}) {
    const tool = this.options.clientTools?.[name];
    const handler = typeof tool === "function" ? tool : tool?.handler;
    this.options.onToolCall?.({ name, arguments: args, kind: tool?.kind ?? "act" });
    let result, failed = false;
    try {
      if (!handler) throw new Error(`Tool ${name} is not available on this screen.`);
      result = await handler(args ?? {});
      result = typeof result === "string" ? result : JSON.stringify(result ?? "ok");
    } catch (error) {
      result = String(error?.message ?? error); failed = true;
    }
    this._send({ type: "tool_result", id, result, is_error: failed, ...report });
    this.options.onToolResult?.({ name, result, isError: failed, ...report });
  }

  // Dip the agent's voice while someone talks over it; the server decides what happens next.
  // The dip eases in (most of the way down in a fifth of a second) and springs back. A real
  // interruption lasts, so it still gets a clear dip; a click or a scrap of the agent's own echo
  // is over before the dip is deep enough to hear.
  _duck(on) {
    if (!this._gain) return;
    this._gain.gain.setTargetAtTime(on ? this._volume * 0.25 : this._volume, this._playContext.currentTime, on ? 0.08 : 0.03);
  }

  // -- plumbing ---------------------------------------------------------------------------

  _send(message) { if (this._socket?.readyState === WebSocket.OPEN) this._socket.send(JSON.stringify(message)); }
  _setStatus(status) { if (status !== this.status) { this.status = status; this.options.onStatusChange?.({ status }); } }
  _setMode(mode) { if (mode !== this.mode) { this.mode = mode; this.options.onModeChange?.({ mode }); } }

  _teardown(reason) {
    if (this.status === "disconnected") return;
    this._toolSound(false);
    this._closeLoop();
    this._socket?.close();
    this._mic?.getTracks().forEach((track) => track.stop());
    this._captureContext?.close();
    this._playContext?.close();
    this._setStatus("disconnected");
    this.options.onDisconnect?.({ reason });
  }
}

function spectrum(analyser) {
  if (!analyser) return new Uint8Array(0);
  const data = new Uint8Array(analyser.frequencyBinCount);
  analyser.getByteFrequencyData(data);
  return data;
}

function level(analyser) {
  const data = spectrum(analyser);
  if (!data.length) return 0;
  let sum = 0;
  for (const value of data) sum += value;
  return sum / data.length / 255;
}
