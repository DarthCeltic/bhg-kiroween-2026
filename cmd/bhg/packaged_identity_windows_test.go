//go:build windows

package main

import (
	"errors"
	"testing"
	"unicode/utf16"
)

func TestPackageFamilyNameFromQueryUsesOSReturnedBufferLength(t *testing.T) {
	want := "DarthCeltic.BHG_abcdef"
	calls := 0
	query := func(length *uint32, family []uint16) uint32 {
		calls++
		if len(family) == 0 {
			*length = uint32(len(utf16.Encode([]rune(want))) + 1)
			return win32ErrorInsufficientBuffer
		}
		encoded := utf16.Encode([]rune(want + "\x00"))
		if uint32(len(encoded)) > *length {
			return win32ErrorInsufficientBuffer
		}
		copy(family, encoded)
		return 0
	}

	got, err := packageFamilyNameFromQuery(query)
	if err != nil || got != want || calls != 2 {
		t.Fatalf("packageFamilyNameFromQuery() = (%q, %v), calls=%d; want (%q, nil), calls=2", got, err, calls, want)
	}
}

func TestPackageFamilyNameFromQueryRejectsMissingOrMalformedIdentity(t *testing.T) {
	tests := []struct {
		name  string
		query func(*uint32, []uint16) uint32
		want  error
	}{
		{name: "unpackaged process", query: func(*uint32, []uint16) uint32 { return appModelErrorNoPackage }, want: errNoPackageIdentity},
		{name: "unexpected first result", query: func(*uint32, []uint16) uint32 { return 5 }},
		{name: "invalid required length", query: func(length *uint32, _ []uint16) uint32 {
			*length = maxPackageFamilyNameChars + 1
			return win32ErrorInsufficientBuffer
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := packageFamilyNameFromQuery(test.query)
			if test.want != nil && !errors.Is(err, test.want) {
				t.Fatalf("packageFamilyNameFromQuery() error = %v, want %v", err, test.want)
			}
			if test.want == nil && err == nil {
				t.Fatalf("packageFamilyNameFromQuery() = %q, nil; want an error", got)
			}
		})
	}
}

func TestPackagedBrokerDetectionKeepsUnpackagedDevelopmentSeparate(t *testing.T) {
	_, err := currentPackageFamilyName()
	if err != nil && !errors.Is(err, errNoPackageIdentity) {
		t.Fatalf("currentPackageFamilyName() error = %v, want package identity or the documented no-package result", err)
	}
	if err == nil {
		t.Skip("the test runner already has a package identity")
	}
	handled, err := runInstalledPackageUIBrokerIfPackaged()
	if err != nil || handled {
		t.Fatalf("runInstalledPackageUIBrokerIfPackaged() = (%t, %v), want (false, nil) for an unpackaged process", handled, err)
	}
}
