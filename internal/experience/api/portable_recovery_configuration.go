package api

import (
	"errors"
	"net/http"
	"reflect"

	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

// ConfigurePortableRecoveryOwner attaches a service-owned portable recovery
// capability before the API handler is exposed to requests.
func ConfigurePortableRecoveryOwner(handler http.Handler, owner privatepersonal.PortableRecoveryOwner) error {
	if nilPortableRecoveryOwner(owner) {
		return errors.New("a service-owned portable recovery workflow is required")
	}
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable == nil || closeable.api == nil {
		return errors.New("portable recovery requires a service-owned BHG API handler")
	}
	if !nilPortableRecoveryOwner(closeable.api.portableRecoveryOwner) {
		return errors.New("BHG portable recovery is already configured")
	}
	closeable.api.portableRecoveryOwner = owner
	return nil
}

// ConfigureSyntheticPortableRecoveryOwner attaches the portable recovery
// workflow to the fixed synthetic-only store without enabling the general
// Passport API surface on an unqualified service.
func ConfigureSyntheticPortableRecoveryOwner(
	handler http.Handler,
	store privatepersonal.Store,
	owner privatepersonal.PortableRecoveryOwner,
) error {
	if nilPortableRecoveryStatusReader(store) || nilPortableRecoveryOwner(owner) {
		return errors.New("a service-owned synthetic store and portable recovery workflow are required")
	}
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable == nil || closeable.api == nil {
		return errors.New("portable recovery requires a service-owned BHG API handler")
	}
	if !nilPortableRecoveryOwner(closeable.api.portableRecoveryOwner) || !nilPortableRecoveryStatusReader(closeable.api.portableRecoveryStatusStore) {
		return errors.New("BHG portable recovery is already configured")
	}
	closeable.api.portableRecoveryOwner = owner
	closeable.api.portableRecoveryStatusStore = store
	return nil
}

func nilPortableRecoveryOwner(owner privatepersonal.PortableRecoveryOwner) bool {
	return nilPortableRecoveryDependency(owner)
}

func nilPortableRecoveryStatusReader(store portableRecoveryStatusReader) bool {
	return nilPortableRecoveryDependency(store)
}

func nilPortableRecoveryDependency(dependency any) bool {
	if dependency == nil {
		return true
	}
	value := reflect.ValueOf(dependency)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}
