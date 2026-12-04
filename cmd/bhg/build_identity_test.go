package main

import (
	"runtime"
	"runtime/debug"
	"testing"
)

func TestBuildIdentityFromInfo(t *testing.T) {
	tests := []struct {
		name      string
		info      *debug.BuildInfo
		revision  string
		modified  string
		goVersion string
	}{
		{
			name: "valid VCS metadata",
			info: &debug.BuildInfo{
				GoVersion: "go1.27.2",
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "0123456789abcdef0123456789abcdef01234567"},
					{Key: "vcs.modified", Value: "true"},
				},
			},
			revision:  "0123456789abcdef0123456789abcdef01234567",
			modified:  "true",
			goVersion: "go1.27.2",
		},
		{
			name: "invalid or missing VCS metadata",
			info: &debug.BuildInfo{
				GoVersion: "go1.27.2",
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "not-a-revision"},
					{Key: "vcs.modified", Value: "maybe"},
				},
			},
			revision:  "unavailable",
			modified:  "unknown",
			goVersion: "go1.27.2",
		},
		{
			name:      "build info unavailable",
			revision:  "unavailable",
			modified:  "unknown",
			goVersion: runtime.Version(),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := buildIdentityFromInfo(test.info)
			if got.revision != test.revision || got.modified != test.modified || got.goVersion != test.goVersion {
				t.Fatalf("build identity = %#v, want revision %q, modified %q, Go %q", got, test.revision, test.modified, test.goVersion)
			}
		})
	}
}

func TestBuildIdentityUsesExplicitFallbackOnlyWhenGoVCSMetadataIsUnavailable(t *testing.T) {
	fallbackRevision := "0123456789abcdef0123456789abcdef01234567"
	tests := []struct {
		name             string
		info             *debug.BuildInfo
		fallbackRevision string
		fallbackModified string
		revision         string
		modified         string
	}{
		{
			name:             "source export receives its explicit base identity",
			fallbackRevision: fallbackRevision,
			fallbackModified: "true",
			revision:         fallbackRevision,
			modified:         "true",
		},
		{
			name:             "embedded VCS identity takes precedence",
			fallbackRevision: fallbackRevision,
			fallbackModified: "true",
			info: &debug.BuildInfo{Settings: []debug.BuildSetting{
				{Key: "vcs.revision", Value: "fedcba9876543210fedcba9876543210fedcba98"},
				{Key: "vcs.modified", Value: "false"},
			}},
			revision: "fedcba9876543210fedcba9876543210fedcba98",
			modified: "false",
		},
		{
			name:             "invalid fallback stays unavailable",
			fallbackRevision: "short",
			fallbackModified: "yes",
			revision:         "unavailable",
			modified:         "unknown",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := buildIdentityWithFallback(test.info, test.fallbackRevision, test.fallbackModified)
			if got.revision != test.revision || got.modified != test.modified {
				t.Fatalf("build identity = %#v, want revision %q and modified %q", got, test.revision, test.modified)
			}
		})
	}
}

func TestValidVCSRevision(t *testing.T) {
	for _, test := range []struct {
		name     string
		revision string
		valid    bool
	}{
		{name: "sha1", revision: "0123456789abcdef0123456789abcdef01234567", valid: true},
		{name: "sha256", revision: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", valid: true},
		{name: "short revision", revision: "0123456"},
		{name: "non-hex revision", revision: "0123456789abcdef0123456789abcdef0123456g"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := validVCSRevision(test.revision); got != test.valid {
				t.Fatalf("validVCSRevision(%q) = %t, want %t", test.revision, got, test.valid)
			}
		})
	}
}
