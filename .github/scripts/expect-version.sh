#!/bin/bash
# Runs an install command until the aviator it installs reports the version in $TAG. GitHub and fury can take a few
# minutes to serve a new release, so a wrong version is retried; a failed install isn't.
# Usage: expect-version.sh <path to aviator> <install command>
set -eu

for _ in {1..10}; do
	bash -euc "$2"
	version=$("$1" version)
	if [ "$version" = "$TAG" ]; then
		echo "Installed $version"
		exit 0
	fi
	echo "Got $version, want $TAG; retrying in 30s"
	sleep 30
done
exit 1
