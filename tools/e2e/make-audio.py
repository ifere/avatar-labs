"""The recording the end-to-end check plays into the page's microphone: a visitor who asks the
agent a question, asks it to change its face, keeps it talking while the face is unplugged, and
asks for voice only. Writes <out>.wav (48 kHz mono) and <out>.json (when each line is said).

    python3 make-audio.py <say voice> <out.wav>
"""
import array
import json
import subprocess
import sys
import tempfile
import wave
from pathlib import Path

RATE = 48000
# (seconds into the recording, what is said)
SCRIPT = [
    (14.0, "What do you do?"),
    (27.0, "Switch your face to Sol, please."),
    (41.0, "Tell me about Immanuel's work, in three sentences."),
    (62.0, "Go voice only, please."),
]
LENGTH = 74.0


def spoken(voice: str, text: str, folder: str) -> bytes:
    path = str(Path(folder) / "line.wav")
    subprocess.run(["say", "-v", voice, "-o", path, f"--data-format=LEI16@{RATE}", text], check=True)
    with wave.open(path) as line:
        samples = array.array("h", line.readframes(line.getnframes()))
    loud = [i for i, sample in enumerate(samples) if abs(sample) > 300]
    return samples[loud[0] : loud[-1] + 1].tobytes()


def main(voice: str, out: str) -> None:
    audio, lines = b"", []
    with tempfile.TemporaryDirectory() as folder:
        for at, text in SCRIPT:
            audio += b"\0\0" * (round(at * RATE) - len(audio) // 2)
            audio += spoken(voice, text, folder)
            lines.append({"at": at, "says": text, "ends": round(len(audio) / 2 / RATE, 2)})
    audio += b"\0\0" * (round(LENGTH * RATE) - len(audio) // 2)
    with wave.open(out, "wb") as recording:
        recording.setnchannels(1)
        recording.setsampwidth(2)
        recording.setframerate(RATE)
        recording.writeframes(audio)
    Path(out).with_suffix(".json").write_text(json.dumps({"voice": voice, "seconds": LENGTH, "lines": lines}, indent=1))
    print(f"{out}: {LENGTH:.0f} s, {len(lines)} lines")


if __name__ == "__main__":
    main(sys.argv[1], sys.argv[2])
