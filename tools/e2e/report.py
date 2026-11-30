"""Print what the demo page reported during the end-to-end check, and judge it.

    python3 report.py <run.jsonl>
"""
import json
import sys


def main(path: str) -> int:
    rows = [json.loads(line) for line in open(path) if line.strip()]
    began = rows[0]["at"]
    at = lambda row: (row["at"] - began) / 1000  # noqa: E731
    for row in rows:
        if row["what"] in ("frames", "clicked", "ready", "screen"):
            continue
        more = {k: v for k, v in row.items() if k not in ("at", "what")}
        print(f"{at(row):6.1f}  {row['what']:10} {json.dumps(more)[:140]}")

    faces = [row for row in rows if row["what"] == "face"]
    frames = [row for row in rows if row["what"] == "frames"]
    unplugged = next((at(row) for row in rows if row["what"] == "unplugged"), None)
    checks = []

    first = next((row for row in faces if row["seen"]), None)
    asked = next((row for row in faces if row["why"] == "connecting"), None)
    checks.append(("a face was put on and seen", first is not None,
                   f"{at(first) - at(asked):.1f} s after it was asked for" if first and asked else ""))
    checks.append(("the agent changed its face with the tool", any(row["face"] == "sol" and row["seen"] for row in faces), ""))
    fell = next((row for row in faces if unplugged and at(row) > unplugged and not row["seen"] and row["face"] != "none"), None)
    checks.append(("unplugged, it fell back to voice", fell is not None,
                   f"{at(fell) - unplugged:.1f} s after the video stopped" if fell else ""))
    spoken = [row for row in rows if row["what"] == "said" and row.get("source") == "ai" and fell and at(fell) < at(row)]
    back = next((row for row in faces if fell and at(row) > at(fell) and row["seen"]), None)
    during = [row for row in spoken if back is None or at(row) < at(back)]
    checks.append(("the agent went on talking while it had no face", bool(during), f"{len(during)} phrases" if during else ""))
    checks.append(("the face came back by itself", back is not None,
                   f"{at(back) - unplugged:.1f} s after it was unplugged" if back else ""))
    checks.append(("the agent took its face off when asked", bool(faces) and faces[-1]["face"] == "none", ""))
    # A second counts if a face had been seen for all of it: not the second a face was put on
    # or changed, when the old picture has stopped and the new one is not yet shown.
    changes = [at(row) for row in faces if not row["seen"]]
    settled = lambda t: first and at(first) + 2 < t and all(not (c - 1.5 < t < c + 2.5) for c in changes)  # noqa: E731
    steady = [row["drawn"] for row in frames if settled(at(row)) and (not unplugged or at(row) < unplugged)]
    checks.append(("the picture was steady while a face was on", bool(steady) and min(steady) >= 20,
                   f"{min(steady)} to {max(steady)} frames a second" if steady else ""))

    print()
    for what, ok, detail in checks:
        print(f"{'ok   ' if ok else 'WRONG'} {what}{': ' + detail if detail else ''}")
    return 0 if all(ok for _, ok, _ in checks) else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1]))
