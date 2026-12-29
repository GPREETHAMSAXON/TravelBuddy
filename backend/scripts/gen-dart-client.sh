#!/usr/bin/env bash
# Generate the Flutter app's typed API client from the OpenAPI spec.
#
# Output: backend/clients/dart/travelbuddy_api (a Dart package).
# The Flutter app depends on it with a path dependency in pubspec.yaml:
#
#   dependencies:
#     travelbuddy_api:
#       path: backend/clients/dart/travelbuddy_api
#
# Requires Docker. Run from anywhere: ./backend/scripts/gen-dart-client.sh
set -euo pipefail

BACKEND_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
GENERATOR_IMAGE="openapitools/openapi-generator-cli:v7.24.0"
OUT_DIR="clients/dart/travelbuddy_api"

rm -rf "${BACKEND_DIR:?}/${OUT_DIR}"

docker run --rm \
  -u "$(id -u):$(id -g)" \
  -v "${BACKEND_DIR}:/local" \
  "${GENERATOR_IMAGE}" generate \
  -i /local/openapi/travelbuddy.yaml \
  -g dart-dio \
  -o "/local/${OUT_DIR}" \
  --additional-properties=pubName=travelbuddy_api,pubAuthor=TravelBuddy,serializationLibrary=json_serializable,dateLibrary=core,nullableFields=true

echo "Generated ${OUT_DIR}. Next:"
echo "  cd ${BACKEND_DIR}/${OUT_DIR} && dart pub get && dart run build_runner build --delete-conflicting-outputs"
