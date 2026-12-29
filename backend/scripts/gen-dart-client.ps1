# Windows version of gen-dart-client.sh. Requires Docker Desktop.
# Run from PowerShell:  .\backend\scripts\gen-dart-client.ps1
$ErrorActionPreference = "Stop"

$BackendDir = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$Image = "openapitools/openapi-generator-cli:v7.24.0"
$OutDir = "clients/dart/travelbuddy_api"
$Target = Join-Path $BackendDir $OutDir

if (Test-Path $Target) { Remove-Item -Recurse -Force $Target }

docker run --rm `
  -v "${BackendDir}:/local" `
  $Image generate `
  -i /local/openapi/travelbuddy.yaml `
  -g dart-dio `
  -o "/local/$OutDir" `
  --additional-properties=pubName=travelbuddy_api,pubAuthor=TravelBuddy,serializationLibrary=json_serializable,dateLibrary=core,nullableFields=true

if ($LASTEXITCODE -ne 0) { throw "openapi-generator failed" }

Write-Host "Generated $OutDir. Next:"
Write-Host "  cd $Target; dart pub get; dart run build_runner build --delete-conflicting-outputs"
