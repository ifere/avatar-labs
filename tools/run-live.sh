#!/bin/sh
# Run the gateway against hosted engines, with its keys read from Google Secret Manager at start
# and held only in its environment. Prints nothing secret.
#
#   LABS_ENGINE               the hosted engine's address
#   LABS_GCP_PROJECT          the project whose Secret Manager holds the keys
#   LABS_ENGINE_SECRET        the name of the secret with the engine's key
#   LABS_ELEVENLABS_SECRET    (optional) the name of the secret with the ElevenLabs key
#   LABS_ELEVENLABS_PROJECT   (optional) its project, if not LABS_GCP_PROJECT
#   LABS_ELEVENLABS_AGENT     (optional) the ElevenLabs agent
set -e
here="$(cd "$(dirname "$0")/.." && pwd)"
export CLOUDSDK_CORE_DISABLE_PROMPTS=1
: "${LABS_ENGINE:?set LABS_ENGINE}" "${LABS_GCP_PROJECT:?set LABS_GCP_PROJECT}" "${LABS_ENGINE_SECRET:?set LABS_ENGINE_SECRET}"
LABS_ENGINE_KEY="$(gcloud secrets versions access latest --secret "$LABS_ENGINE_SECRET" --project "$LABS_GCP_PROJECT")"
export LABS_ENGINE LABS_ENGINE_KEY
if [ -n "${LABS_ELEVENLABS_SECRET:-}" ]; then
  LABS_ELEVENLABS_KEY="$(gcloud secrets versions access latest --secret "$LABS_ELEVENLABS_SECRET" --project "${LABS_ELEVENLABS_PROJECT:-$LABS_GCP_PROJECT}")"
  export LABS_ELEVENLABS_KEY
fi
cd "$here" && exec bin/labs
