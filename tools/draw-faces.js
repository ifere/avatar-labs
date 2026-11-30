// Draws the lab's two stand-in faces as short loops (idle and talking), frame by frame, for
// ffmpeg to encode (see tools/make-faces.sh). They are bench equipment, not products: a face
// that needs no vendor and no key, so the switching can be built and tested against something.
//
//   electron tools/draw-faces.js <out-folder>
const { app, BrowserWindow } = require('electron');
const fs = require('fs');
const path = require('path');

const FACES = {
  ada: { skin: '#f0c9a5', hair: '#3b2a20', top: '#d9534f', back: '#1b2a4a', bun: true },
  sol: { skin: '#a8734f', hair: '#16161a', top: '#2f8f83', back: '#2a1f3d', bun: false },
};
const FRAMES = 50; // two seconds at 25 a second
const SIZE = 480;

const draw = `(face, talking, frame, frames, size) => {
  const c = document.createElement('canvas'); c.width = c.height = size;
  const g = c.getContext('2d'); const t = frame / frames; const u = size / 480;
  g.scale(u, u);
  g.fillStyle = face.back; g.fillRect(0, 0, 480, 480);
  const bob = Math.sin(t * 2 * Math.PI) * (talking ? 3 : 1.5);
  g.translate(0, bob);
  g.fillStyle = face.top; g.beginPath(); g.ellipse(240, 500, 190, 150, 0, 0, 7); g.fill();          // shoulders
  g.fillStyle = face.skin; g.fillRect(212, 300, 56, 70);                                             // neck
  g.fillStyle = face.hair; g.beginPath(); g.ellipse(240, 205, 128, 138, 0, 0, 7); g.fill();          // hair behind
  if (face.bun) { g.beginPath(); g.arc(240, 70, 42, 0, 7); g.fill(); }
  g.fillStyle = face.skin; g.beginPath(); g.ellipse(240, 225, 104, 122, 0, 0, 7); g.fill();          // head
  g.fillStyle = face.hair; g.beginPath(); g.ellipse(240, 128, 108, 52, 0, Math.PI, 0); g.fill();      // fringe
  const blink = t > 0.46 && t < 0.52 ? 0.12 : 1;
  for (const x of [198, 282]) {
    g.fillStyle = '#fff'; g.beginPath(); g.ellipse(x, 215, 17, 13 * blink, 0, 0, 7); g.fill();
    g.fillStyle = '#20242c'; g.beginPath(); g.ellipse(x + 2, 216, 8, 9 * blink, 0, 0, 7); g.fill();
    g.strokeStyle = face.hair; g.lineWidth = 6; g.lineCap = 'round';
    g.beginPath(); g.moveTo(x - 20, 186 - (talking ? 2 : 0)); g.lineTo(x + 20, 184 - (talking ? 2 : 0)); g.stroke();
  }
  g.strokeStyle = 'rgba(0,0,0,.18)'; g.lineWidth = 4; g.beginPath(); g.moveTo(240, 228); g.lineTo(233, 262); g.lineTo(246, 264); g.stroke();
  // The mouth: at rest a small smile; talking, it opens and closes on two rhythms at once,
  // so that it does not look like a metronome.
  const open = talking ? Math.max(0, 0.55 * Math.abs(Math.sin(t * 10 * Math.PI)) + 0.45 * Math.abs(Math.sin(t * 6 * Math.PI + 1))) : 0;
  if (open > 0.08) {
    g.fillStyle = '#5a1f24'; g.beginPath(); g.ellipse(240, 300, 30 - open * 4, 5 + open * 18, 0, 0, 7); g.fill();
    g.fillStyle = '#fff'; g.fillRect(222, 294 - open * 12, 36, 5);
  } else {
    g.strokeStyle = '#8a3a3a'; g.lineWidth = 6; g.lineCap = 'round';
    g.beginPath(); g.moveTo(212, 296); g.quadraticCurveTo(240, 312, 268, 296); g.stroke();
  }
  return c.toDataURL('image/png');
}`;

app.whenReady().then(async () => {
  const out = process.argv[2];
  const win = new BrowserWindow({ show: false });
  await win.loadURL('about:blank');
  for (const [name, face] of Object.entries(FACES)) {
    for (const mood of ['idle', 'talking']) {
      const folder = path.join(out, name, mood);
      fs.mkdirSync(folder, { recursive: true });
      for (let frame = 0; frame < FRAMES; frame++) {
        const url = await win.webContents.executeJavaScript(`(${draw})(${JSON.stringify(face)}, ${mood === 'talking'}, ${frame}, ${FRAMES}, ${SIZE})`);
        fs.writeFileSync(path.join(folder, `${String(frame).padStart(3, '0')}.png`), Buffer.from(url.split(',')[1], 'base64'));
      }
    }
  }
  app.quit();
});
