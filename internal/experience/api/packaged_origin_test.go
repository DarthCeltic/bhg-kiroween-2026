package api

import (
	"context"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
)

func TestPackagedUIOriginUsesLocalhostWebAuthnScope(t *testing.T) {
	origin, err := url.Parse(PackagedUIOrigin)
	if err != nil {
		t.Fatalf("parse packaged UI origin %q: %v", PackagedUIOrigin, err)
	}
	if origin.Scheme != "http" || origin.Hostname() != "localhost" || origin.Port() != "8787" ||
		origin.User != nil || origin.Path != "" || origin.RawQuery != "" || origin.Fragment != "" {
		t.Fatalf("packaged UI origin = %q; want exact http://localhost:8787 origin", PackagedUIOrigin)
	}
	if !validLocalOrigin(PackagedUIOrigin) {
		t.Fatalf("packaged UI origin %q is not admitted by the protected API", PackagedUIOrigin)
	}
	for _, untrustedOrigin := range []string{
		"http://localhost.evil:8787",
		"https://localhost:8787",
		"http://localhost:8788",
		"https://bhg.local",
	} {
		if validLocalOrigin(untrustedOrigin) {
			t.Errorf("origin %q unexpectedly matches the packaged WebAuthn origin", untrustedOrigin)
		}
	}

	manager, err := ownerauth.Open(filepath.Join(t.TempDir(), "owner-auth.db"), origin.Hostname(), PackagedUIOrigin)
	if err != nil {
		t.Fatalf("open owner verifier for the packaged WebAuthn origin: %v", err)
	}
	defer func() {
		if err := manager.Close(); err != nil {
			t.Errorf("close owner verifier: %v", err)
		}
	}()
	status, err := manager.Status(context.Background())
	if err != nil {
		t.Fatalf("read owner verifier status: %v", err)
	}
	if status.Enrolled || status.RPID != "localhost" || status.Origin != PackagedUIOrigin {
		t.Fatalf("owner verifier status = %+v; want unenrolled localhost scope at %q", status, PackagedUIOrigin)
	}
}
