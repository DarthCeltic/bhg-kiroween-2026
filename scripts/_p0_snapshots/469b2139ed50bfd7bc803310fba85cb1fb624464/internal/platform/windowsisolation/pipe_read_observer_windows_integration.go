//go:build windows && windowsisolationintegration

package windowsisolation

import (
	"context"
	"errors"
	"net/http"
)

// ServeHTTPWithReadObserver exposes bytes returned by the verified pipe to an
// integration-test observer before net/http parses them. The observer runs
// synchronously and must not retain or mutate the supplied buffer.
func (p *PackagePipe) ServeHTTPWithReadObserver(
	ctx context.Context,
	expected *AppContainerProcess,
	server *http.Server,
	observeRead func([]byte),
) error {
	if observeRead == nil {
		return errors.New("a verified-pipe read observer is required")
	}
	return p.serveHTTP(ctx, expected, server, observeRead)
}
