#!/bin/sh
# Draw the stand-in faces and encode each loop as VP8 in an IVF file, which is what the gateway
# plays (assets/faces/<name>/{idle,talking}.ivf). Needs an Electron binary and ffmpeg.
#
#   ELECTRON=/path/to/electron tools/make-faces.sh
set -e
here="$(cd "$(dirname "$0")/.." && pwd)"
frames="$(mktemp -d)"
"${ELECTRON:?set ELECTRON to an electron binary}" "$here/tools/draw-faces.js" "$frames"
for face in "$frames"/*; do
  name="$(basename "$face")"
  mkdir -p "$here/assets/faces/$name"
  for mood in idle talking; do
    # One keyframe, at the start: a loop can then be entered only at its first frame, which is
    # where the gateway always enters it.
    ffmpeg -loglevel error -y -framerate 25 -i "$face/$mood/%03d.png" -c:v libvpx -b:v 600k \
      -g 50 -keyint_min 50 -auto-alt-ref 0 -pix_fmt yuv420p "$here/assets/faces/$name/$mood.ivf"
  done
done
rm -rf "$frames"
ls -la "$here"/assets/faces/*/
