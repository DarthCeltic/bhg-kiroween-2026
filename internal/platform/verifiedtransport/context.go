package verifiedtransport

import (
	"context"
	"net/http"
)

// PackagePipeClient identifies a packaged client whose operating-system PID
// and AppContainer SID were verified before the HTTP request was read.
type PackagePipeClient struct {
	PID             uint32
	AppContainerSID string
}

type packagePipeClientKey struct{}

// PackagedBrokerPipeClient identifies the BHG broker process accepted by the
// LocalService pipe after its PID, installed package family, owner SID, and
// executable path were checked by the Windows transport adapter.
type PackagedBrokerPipeClient struct {
	PID           uint32
	PackageFamily string
}

type packagedBrokerPipeClientKey struct{}

// WithVerifiedPackagePipeClientContext adds a client already authenticated by
// the package-pipe adapter to a request context.
func WithVerifiedPackagePipeClientContext(ctx context.Context, client PackagePipeClient) context.Context {
	if ctx == nil || client.PID == 0 || client.AppContainerSID == "" {
		return ctx
	}
	return context.WithValue(ctx, packagePipeClientKey{}, client)
}

// WithVerifiedPackagePipeClient marks requests received on an already-verified
// package pipe. Only the Windows pipe adapter should install this middleware.
func WithVerifiedPackagePipeClient(next http.Handler, client PackagePipeClient) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if client.PID == 0 || client.AppContainerSID == "" {
			http.Error(w, "verified package identity is incomplete", http.StatusForbidden)
			return
		}
		ctx := WithVerifiedPackagePipeClientContext(r.Context(), client)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// PackagePipeClientFromContext returns the process identity attached by the
// verified Windows pipe adapter, when this request used that transport.
func PackagePipeClientFromContext(ctx context.Context) (PackagePipeClient, bool) {
	if ctx == nil {
		return PackagePipeClient{}, false
	}
	client, ok := ctx.Value(packagePipeClientKey{}).(PackagePipeClient)
	return client, ok && client.PID != 0 && client.AppContainerSID != ""
}

// WithVerifiedPackagedBrokerPipeClientContext adds a LocalService-pipe peer
// whose process identity was verified by the Windows service listener.
func WithVerifiedPackagedBrokerPipeClientContext(ctx context.Context, client PackagedBrokerPipeClient) context.Context {
	if ctx == nil || client.PID == 0 || client.PackageFamily == "" {
		return ctx
	}
	return context.WithValue(ctx, packagedBrokerPipeClientKey{}, client)
}

// PackagedBrokerPipeClientFromContext returns the verified BHG broker process
// accepted on the product-service pipe, when this request used that transport.
func PackagedBrokerPipeClientFromContext(ctx context.Context) (PackagedBrokerPipeClient, bool) {
	if ctx == nil {
		return PackagedBrokerPipeClient{}, false
	}
	client, ok := ctx.Value(packagedBrokerPipeClientKey{}).(PackagedBrokerPipeClient)
	return client, ok && client.PID != 0 && client.PackageFamily != ""
}
