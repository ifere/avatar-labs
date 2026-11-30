// The demo page: the engine's own browser client for the voice, and a video element for the
// face. The page does not decide what is seen: the gateway tells it ("face" messages), and it
// shows the video while the face is there and an orb while it is not.
import { Conversation } from './voice.js';

const $ = (id) => document.getElementById(id);
const stage = $('stage'), state = $('state'), said = $('said'), video = document.querySelector('video');
const asked = new URLSearchParams(location.search);
const testing = asked.has('test');
const noted = (what, more = {}) => testing && console.log('LABS ' + JSON.stringify({ at: Date.now(), what, ...more }));

let call = null, peer = null, wearing = 'none';

function line(text, kind = '') {
  const row = document.createElement('div');
  row.className = kind;
  row.textContent = text;
  said.appendChild(row);
  said.scrollTop = said.scrollHeight;
}

// What the gateway says about the face: which one is on, and whether it can be seen.
function faceIs({ face, seen, why }) {
  noted('face', { face, seen, why });
  const changed = face !== wearing;
  wearing = face;
  stage.classList.toggle('seen', Boolean(seen));
  state.classList.toggle('fallback', face !== 'none' && !seen && why !== 'connecting');
  if (face === 'none') state.textContent = 'Voice only';
  else if (seen) state.textContent = `Seen as ${face}`;
  else if (why === 'connecting') state.textContent = `Putting on ${face}…`;
  else { state.textContent = `Voice only: ${why}`; line(`The face dropped (${why}). The call carries on by voice.`, 'note'); }
  if (seen && !changed) line('The face is back.', 'note');
  for (const button of document.querySelectorAll('#faces button')) button.classList.toggle('on', button.dataset.face === face);
  $('unplug').disabled = !seen;
}

// One WebRTC connection that only receives: the face's video, whichever face it is.
async function openScreen(id) {
  peer = new RTCPeerConnection();
  peer.addTransceiver('video', { direction: 'recvonly' });
  peer.ontrack = ({ streams, track }) => { video.srcObject = streams[0] ?? new MediaStream([track]); };
  await peer.setLocalDescription(await peer.createOffer());
  await new Promise((done) => {
    if (peer.iceGatheringState === 'complete') return done();
    peer.onicegatheringstatechange = () => peer.iceGatheringState === 'complete' && done();
  });
  const answer = await fetch(`/v1/calls/${id}/screen`, { method: 'POST', body: peer.localDescription.sdp });
  if (!answer.ok) throw new Error('the gateway would not open a screen');
  await peer.setRemoteDescription({ type: 'answer', sdp: await answer.text() });
  if (testing) {   // count the frames that are really drawn, once a second
    let frames = 0;
    const count = () => { frames++; video.requestVideoFrameCallback(count); };
    video.requestVideoFrameCallback(count);
    setInterval(async () => {
      const video = [...(await peer.getStats()).values()].find((report) => report.type === 'inbound-rtp');
      noted('frames', { drawn: frames, keyframes: video?.keyFramesDecoded, asked_again: video?.pliCount, freezes: video?.freezeCount, dropped: video?.framesDropped });
      frames = 0;
    }, 1000);
  }
}

async function facesToChoose() {
  const { faces, agent } = await (await fetch('/v1/faces')).json();
  for (const face of ['none', ...faces]) {
    const button = document.createElement('button');
    button.textContent = face === 'none' ? 'None' : face[0].toUpperCase() + face.slice(1);
    button.dataset.face = face;
    button.disabled = true;
    button.onclick = () => call?.sendOther({ type: 'face', face });
    $('faces').appendChild(button);
  }
  return agent;
}

// The engines the gateway can place a call on, and the models each offers.
async function enginesToChoose() {
  const { engines } = await (await fetch('/v1/engines')).json();
  const engine = $('engine'), model = $('model');
  const models = () => {
    const offered = engines.find((e) => e.engine === engine.value)?.models ?? [];
    model.replaceChildren(new Option("the agent's own model", ''), ...offered.map((name) => new Option(name, name)));
  };
  engine.replaceChildren(...engines.map((e) => new Option(e.engine, e.engine)));
  engine.onchange = models;
  if (asked.get('engine')) engine.value = asked.get('engine');
  models();
  if (asked.get('model')) model.value = asked.get('model');
}
enginesToChoose();

let agent = 'bebo';   // until the gateway says which agent it serves
facesToChoose().then((name) => { agent = name; });

function ended() {
  call = null;
  peer?.close(); peer = null;
  video.srcObject = null;
  stage.classList.remove('seen');
  state.textContent = 'Not in a call';
  $('talk').textContent = 'Start talking';
  $('unplug').disabled = true;
  $('engine').disabled = $('model').disabled = false;
  for (const button of document.querySelectorAll('#faces button')) { button.disabled = true; button.classList.remove('on'); }
}

$('talk').onclick = async () => {
  if (call) return call.endSession();
  $('talk').textContent = 'Connecting…';
  try {
    // No await before this: the browser ties the audio to the click.
    const starting = Conversation.startSession({
      url: `${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/v1/call`,
      agent: new URLSearchParams(location.search).get('agent') ?? agent,
      ticket: 'labs',   // the gateway holds the engines' keys; the page needs none
      // A link may name them (?engine=, ?model=), for a page clicked before its lists have loaded.
      start: { engine: asked.get('engine') ?? $('engine').value, model: asked.get('model') ?? $('model').value },
      onMessage: ({ source, message }) => { line(message, source === 'ai' ? 'agent' : ''); noted('said', { source, message }); },
      onToolStatus: (tool) => noted('tool', { name: tool.name, state: tool.state }),
      onOther: (message) => message.type === 'face' && faceIs(message),
      onError: (message) => line(message, 'note'),
      onDisconnect: ended,
    });
    call = await starting;
    noted('ready', { call: call.getId(), engines: call.engines });
    $('engine').disabled = $('model').disabled = true;
    $('talk').textContent = 'End the call';
    state.textContent = 'Voice only';
    for (const button of document.querySelectorAll('#faces button')) button.disabled = false;
    await openScreen(call.getId());
    noted('screen');
    const first = new URLSearchParams(location.search).get('face');
    if (first) call.sendOther({ type: 'face', face: first });
    (function orb() {   // the orb breathes with the agent's voice while there is no face
      if (!call) return;
      document.querySelector('#orb i').style.setProperty('--level', 1 + call.getOutputVolume() * 1.6);
      requestAnimationFrame(orb);
    })();
  } catch (error) {
    line(String(error?.message ?? error), 'note');
    ended();
  }
};

$('unplug').onclick = () => call && fetch(`/v1/calls/${call.getId()}/unplug`, { method: 'POST', body: JSON.stringify({ seconds: 5 }) });

if (testing) window.labs = { start: () => $('talk').click(), unplug: () => $('unplug').click(), face: (face) => call?.sendOther({ type: 'face', face }) };
