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

func currentBuildIdentity() buildIdentity {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return buildIdentityFromInfo(nil)
	}
	return buildIdentityFromInfo(info)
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
