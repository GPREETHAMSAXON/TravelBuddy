#!/usr/bin/env bash
# Emails everyone affected by a personal data breach (see the breach plan
# in the review doc). Dry run first, always:
#
#   ./breach-notice.sh CASE "Subject line"            # count + preview
#   ./breach-notice.sh CASE "Subject line" --send     # send
#
# Put the files in incidents/CASE/ first:
#   notice.txt      the message ({name} becomes each person's name)
#   affected.txt    one user ID or email per line, or the word all
# The record of who was told and when is written to incidents/CASE/,
# for the detailed report to the Data Protection Board.
set -euo pipefail
cd "$(dirname "$0")"
source ./lib.sh
case_id="${1:-}"; subject="${2:-}"; send="${3:-}"
[[ "$case_id" =~ ^[A-Za-z0-9_-]+$ ]] || die "Usage: ./breach-notice.sh CASE \"Subject\" [--send]   (CASE like 2027-01-15-db)"
[ -n "$subject" ] || die "Give the email subject in quotes."
dir="incidents/$case_id"
[ -f "$dir/notice.txt" ] || die "Write the message to $dir/notice.txt first."
[ -f "$dir/affected.txt" ] || die "List who is affected in $dir/affected.txt (user IDs or emails, or the word all)."
to=/incidents/affected.txt
grep -qx '[[:space:]]*all[[:space:]]*' "$dir/affected.txt" && to=all
args=(breach-notice --to "$to" --subject "$subject" --body /incidents/notice.txt)
[ "$send" = "--send" ] && args+=(--send)
if [ "$send" = "--send" ]; then
  read -r -p "Send this notice to everyone listed? Type SEND: " answer
  [ "$answer" = "SEND" ] || die "Stopped; nothing was sent."
fi
# The API image runs as an unprivileged user; let it write the record here
# for the run, then give the folder back.
sudo chown -R 65532:65532 "$dir"; sudo chmod 700 "$dir"
trap 'sudo chown -R "$(id -u):$(id -g)" "$dir"' EXIT
sudo docker compose -f docker-compose.prod.yml run --rm --no-deps \
  -v "$PWD/$dir:/incidents" --entrypoint /usr/local/bin/admin api "${args[@]}"
