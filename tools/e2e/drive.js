// Opens the demo page in a window nobody has to touch, with a recording for a microphone, and
// writes down everything the page reports (lines beginning LABS). Run by tools/e2e/run.sh.
//
//   electron tools/e2e/drive.js <page url> <recording.wav> <log file> <seconds> <unplug at second>
const { app, BrowserWindow } = require('electron');
const fs = require('fs');

const [url, recording, log, seconds, unplugAt] = process.argv.slice(2);
app.commandLine.appendSwitch('autoplay-policy', 'no-user-gesture-required');
app.commandLine.appendSwitch('use-fake-ui-for-media-stream');
app.commandLine.appendSwitch('use-fake-device-for-media-stream');
app.commandLine.appendSwitch('use-file-for-fake-audio-capture', `${recording}%noloop`);
app.commandLine.appendSwitch('disable-features', 'AudioServiceSandbox,AudioServiceOutOfProcess');

app.whenReady().then(async () => {
  const win = new BrowserWindow({ width: 640, height: 900, show: false, webPreferences: { backgroundThrottling: false } });
  win.showInactive();
  win.webContents.setAudioMuted(true);   // the agent's voice is checked by what it says, not heard
  win.webContents.on('console-message', (_event, _level, message) => {
    if (message.startsWith('LABS ')) fs.appendFileSync(log, message.slice(5) + '\n');
    else console.log('page:', message);   // anything else the page said, for whoever reads the driver's log
  });
  await win.loadURL(url);
  const began = Date.now();
  fs.appendFileSync(log, JSON.stringify({ at: began, what: 'clicked' }) + '\n');
  await win.webContents.executeJavaScript('window.labs.start()', true);
  setTimeout(() => {
    fs.appendFileSync(log, JSON.stringify({ at: Date.now(), what: 'unplugged' }) + '\n');
    win.webContents.executeJavaScript('window.labs.unplug()', true);
  }, Number(unplugAt) * 1000);
  setTimeout(async () => {
    fs.writeFileSync(log.replace(/\.jsonl$/, '.png'), (await win.webContents.capturePage()).toPNG());
    app.quit();
  }, Number(seconds) * 1000);
  // A picture while the face is on, for the eye.
  setTimeout(async () => fs.writeFileSync(log.replace(/\.jsonl$/, '-face.png'), (await win.webContents.capturePage()).toPNG()), 22000);
});
