#!/usr/bin/env bash
# Generate the pasteable command from a built online installer and its exact tag.
set -euo pipefail
repo=$1
version=$2
[[ $repo =~ ^[a-zA-Z0-9][a-zA-Z0-9-]*/[a-zA-Z0-9_-][a-zA-Z0-9_.-]*$ ]]
[[ $version =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]
sum=$(sha256sum -- "$3")
sum=${sum%% *}
[[ $sum =~ ^[0-9a-f]{64}$ ]]
cat <<COMMAND
(f=\$(mktemp /tmp/maxpanel.XXXXXXXX) && trap 'rm -f -- "\$f"' EXIT && curl -q -fsSL --proto '=https' --proto-redir '=https' --max-time 90 --max-filesize 262144 https://github.com/$repo/releases/download/$version/install.sh -o "\$f" && echo "$sum  \$f" | sha256sum -c --status - && sudo bash "\$f")
COMMAND
