package api

import (
	"net/http"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestConfigurePayPalAPIReplacesTheStartupAdaptersBeforeServing(t *testing.T) {
	initialIdentity := &fakePayPalIdentityLinker{}
	handler := newPayPalIdentityTestHandler(initialIdentity)
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		t.Fatal("test handler does not expose its API configuration")
	}
	scopes := &fakePayPalScopeChecker{}
	identity := &fakePayPalIdentityLinker{snapshot: execution.PayPalSandboxAccountIdentitySnapshot{Configured: true}}
	if err := ConfigurePayPalAPI(handler, scopes, identity); err != nil {
		t.Fatalf("ConfigurePayPalAPI(): %v", err)
	}
	if closeable.api.paypal != scopes || closeable.api.paypalIdentity != identity {
		t.Fatal("PayPal API did not retain the exact service-owned adapters")
	}
	if initialIdentity.snapshotCalls != 0 {
		t.Fatalf("superseded PayPal identity adapter calls = %d, want none", initialIdentity.snapshotCalls)
	}
}

func TestConfigurePayPalAPIRejectsMissingOrNonProductDependencies(t *testing.T) {
	identity := &fakePayPalIdentityLinker{}
	scopes := &fakePayPalScopeChecker{}
	for _, test := range []struct {
		name     string
		handler  http.Handler
		scopes   PayPalScopeChecker
		identity PayPalIdentityLinker
	}{
		{name: "non-product handler", handler: http.NotFoundHandler(), scopes: scopes, identity: identity},
		{name: "missing scope adapter", handler: newPayPalIdentityTestHandler(identity), scopes: nil, identity: identity},
		{name: "missing identity adapter", handler: newPayPalIdentityTestHandler(identity), scopes: scopes, identity: nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := ConfigurePayPalAPI(test.handler, test.scopes, test.identity); err == nil {
				t.Fatal("ConfigurePayPalAPI() succeeded without all trusted product dependencies")
			}
		})
	}
}
