package api

import (
	"errors"
	"net/http"
	"reflect"
)

// ConfigurePayPalAPI attaches the service-owned Sandbox scope and identity
// adapters before the handler starts serving requests. It does not qualify
// PayPal permissions or enable provider writes.
func ConfigurePayPalAPI(handler http.Handler, scopes PayPalScopeChecker, identity PayPalIdentityLinker) error {
	wrapped, ok := handler.(*closeableHandler)
	if !ok || wrapped.api == nil || nilPayPalAPIConfiguration(scopes) || nilPayPalAPIConfiguration(identity) {
		return errors.New("BHG PayPal API requires its local closeable handler and service-owned scope and identity adapters")
	}
	wrapped.api.paypal = scopes
	wrapped.api.paypalIdentity = identity
	return nil
}

// ConfigurePayPalCredentialSlotAPI attaches the fixed owner-action credential
// slot before the handler is served. It does not enable provider requests or
// change the six PayPal write gates.
func ConfigurePayPalCredentialSlotAPI(handler http.Handler, slot PayPalSandboxCredentialSlotWorkflow) error {
	wrapped, ok := handler.(*closeableHandler)
	if !ok || wrapped.api == nil || nilPayPalAPIConfiguration(slot) {
		return errors.New("BHG PayPal credential slot requires its local closeable handler and service-owned workflow")
	}
	wrapped.api.paypalCredentialSlot = slot
	return nil
}

// ConfigurePayPalRuntimeAPI attaches the service-owned read adapters and the
// fixed credential slot together, so runtime composition cannot expose only a
// partially configured secret workflow.
func ConfigurePayPalRuntimeAPI(
	handler http.Handler,
	scopes PayPalScopeChecker,
	identity PayPalIdentityLinker,
	slot PayPalSandboxCredentialSlotWorkflow,
) error {
	wrapped, ok := handler.(*closeableHandler)
	if !ok || wrapped.api == nil || nilPayPalAPIConfiguration(scopes) ||
		nilPayPalAPIConfiguration(identity) || nilPayPalAPIConfiguration(slot) {
		return errors.New("BHG PayPal runtime requires service-owned scope, identity, and credential-slot workflows")
	}
	wrapped.api.paypal = scopes
	wrapped.api.paypalIdentity = identity
	wrapped.api.paypalCredentialSlot = slot
	return nil
}

func nilPayPalAPIConfiguration(value any) bool {
	if value == nil {
		return true
	}
	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflected.IsNil()
	default:
		return false
	}
}
