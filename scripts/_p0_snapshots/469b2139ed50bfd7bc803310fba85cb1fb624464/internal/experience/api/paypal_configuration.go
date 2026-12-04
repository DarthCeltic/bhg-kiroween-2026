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
