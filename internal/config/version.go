package config

import (
	"runtime/debug"

	"golang.org/x/mod/semver"
)

const VersionDev = "<dev>"

// Version is the version of the aviator CLI.
// It is set automatically when creating release builds.
var Version = VersionDev

func init() {
	if Version == VersionDev {
		if v := GoInstallVersion(); v != "" {
			Version = v
		}
	}
}

// GoInstallVersion returns the module version of a `go install`ed binary, or "" for any other build.
func GoInstallVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok || !semver.IsValid(info.Main.Version) {
		return ""
	}
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" {
			return ""
		}
	}
	return info.Main.Version
}
