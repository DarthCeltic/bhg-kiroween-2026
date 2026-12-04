package main

import (
	"encoding/hex"
	"runtime"
	"runtime/debug"
)

type buildIdentity struct {
	revision  string
	modified  string
	goVersion string
}

// These values are set by private builds from a source export without .git metadata.
// Ordinary builds continue to prefer the VCS information embedded by Go.
var buildRevision string
var buildModified string

func currentBuildIdentity() buildIdentity {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return buildIdentityWithFallback(nil, buildRevision, buildModified)
	}
	return buildIdentityWithFallback(info, buildRevision, buildModified)
}

func buildIdentityWithFallback(info *debug.BuildInfo, fallbackRevision, fallbackModified string) buildIdentity {
	identity := buildIdentityFromInfo(info)
	if identity.revision == "unavailable" && validVCSRevision(fallbackRevision) {
		identity.revision = fallbackRevision
	}
	if identity.modified == "unknown" && (fallbackModified == "true" || fallbackModified == "false") {
		identity.modified = fallbackModified
	}
	return identity
}

func buildIdentityFromInfo(info *debug.BuildInfo) buildIdentity {
	identity := buildIdentity{
		revision:  "unavailable",
		modified:  "unknown",
		goVersion: runtime.Version(),
	}
	if info == nil {
		return identity
	}
	if info.GoVersion != "" {
		identity.goVersion = info.GoVersion
	}
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			if validVCSRevision(setting.Value) {
				identity.revision = setting.Value
			}
		case "vcs.modified":
			if setting.Value == "true" || setting.Value == "false" {
				identity.modified = setting.Value
			}
		}
	}
	return identity
}

func validVCSRevision(revision string) bool {
	if len(revision) != 40 && len(revision) != 64 {
		return false
	}
	_, err := hex.DecodeString(revision)
	return err == nil
}
