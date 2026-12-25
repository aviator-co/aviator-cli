#!/bin/sh
# Signs a Windows binary with Azure Artifact Signing. GoReleaser runs it after every build; it does
# nothing for other platforms, or until the release workflow has the AZURE_* variables.
set -eu

case "$1" in *.exe) ;; *) exit 0 ;; esac
[ -n "${AZURE_SIGNING_ACCOUNT:-}" ] || exit 0

java -jar "$RUNNER_TEMP/jsign.jar" --storetype TRUSTEDSIGNING \
	--keystore "$AZURE_SIGNING_ENDPOINT" --storepass "file:$RUNNER_TEMP/azure-signing-token" \
	--alias "$AZURE_SIGNING_ACCOUNT/$AZURE_SIGNING_PROFILE" --alg SHA-256 "$1"
