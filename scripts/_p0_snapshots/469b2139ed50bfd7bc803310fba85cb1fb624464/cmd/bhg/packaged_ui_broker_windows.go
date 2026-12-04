//go:build windows

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/experience/ui"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/windowsisolation"
)

const (
	bhgPackageFamilyPrefix = "DarthCeltic.BHG_"
	bhgPackagedHostAppID   = "Host"
)

// runPackagedUIBrokerCommand starts the current packaged host when invoked
// without arguments. Explicit package arguments are retained for synthetic
// integration tests and do not qualify a publisher, storage, or owner.
func runPackagedUIBrokerCommand(arguments []string) error {
	if len(arguments) == 0 {
		familyName, err := currentPackageFamilyName()
		if err != nil {
			return fmt.Errorf("read the installed BHG package identity: %w", err)
		}
		if !strings.HasPrefix(strings.ToLower(familyName), strings.ToLower(bhgPackageFamilyPrefix)) {
			return errors.New("the packaged UI entry point must run from the installed BHG package")
		}
		return runPackagedUIBroker(familyName, bhgPackagedHostAppID)
	}

	flags := flag.NewFlagSet("packaged-ui", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	packageFamily := flags.String("package-family", "", "installed package family name")
	appID := flags.String("app-id", "", "application ID within that package family")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if flags.NArg() != 0 || strings.TrimSpace(*packageFamily) == "" || strings.TrimSpace(*appID) == "" {
		return errors.New("usage: bhg packaged-ui --package-family <installed-family> --app-id <app-id>")
	}
	return runPackagedUIBroker(*packageFamily, *appID)
}

func runPackagedUIBroker(packageFamily, appID string) error {
	return runPackagedUIBrokerWithAcceptance(packageFamily, appID, "")
}

func runPackagedUIBrokerWithAcceptance(packageFamily, appID, acceptanceReportPath string) error {
	if strings.TrimSpace(packageFamily) == "" || strings.TrimSpace(appID) == "" || strings.ContainsAny(appID, "!/\\\x00") {
		return errors.New("application ID must be one package-local identifier")
	}

	identityCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	packageSID, err := windowsisolation.ProductServiceAppContainerSID(identityCtx, packageFamily)
	cancel()
	if err != nil {
		return fmt.Errorf("read BHG AppContainer identity from protected service: %w", err)
	}
	return runPackagedUIBrokerWithPackageSID(packageFamily, appID, acceptanceReportPath, packageSID)
}

func runPackagedUIBrokerWithPackageSID(packageFamily, appID, acceptanceReportPath, packageSID string) error {
	if strings.TrimSpace(packageFamily) == "" || strings.TrimSpace(appID) == "" || strings.ContainsAny(appID, "!/\\\x00") {
		return errors.New("application ID must be one package-local identifier")
	}
	pipe, err := windowsisolation.NewPackagePipe(packageSID)
	if err != nil {
		return fmt.Errorf("create package-scoped UI pipe: %w", err)
	}
	defer pipe.Close()

	handler, closeProxy, err := newPackagedBrokerHandler(packageFamily)
	if err != nil {
		return fmt.Errorf("create packaged BHG service proxy: %w", err)
	}
	defer closeProxy()

	hostArguments, err := packagedUIHostArgumentsWithSID(pipe.Name(), packageFamily, acceptanceReportPath, packageSID)
	if err != nil {
		return fmt.Errorf("prepare the packaged BHG UI launch: %w", err)
	}
	process, err := windowsisolation.LaunchPackagedAppContainerWithSID(
		packageFamily,
		packageFamily+"!"+appID,
		hostArguments,
		packageSID,
	)
	if err != nil {
		return fmt.Errorf("activate the installed packaged BHG UI: %w", err)
	}
	defer process.Close()

	server := &http.Server{
		Addr:              "verified-package-pipe",
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Minute,
		WriteTimeout:      30 * time.Minute,
		IdleTimeout:       12 * time.Hour,
		MaxHeaderBytes:    64 * 1024,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	serveResult := make(chan error, 1)
	go func() {
		serveResult <- pipe.ServeHTTP(ctx, process, server)
	}()
	processResult := make(chan packagedProcessResult, 1)
	go func() {
		exitCode, waitErr := process.Wait(context.Background())
		processResult <- packagedProcessResult{exitCode: exitCode, err: waitErr}
	}()

	select {
	case result := <-processResult:
		stop()
		if serveErr := <-serveResult; serveErr != nil && !errors.Is(serveErr, context.Canceled) {
			return errors.Join(result.err, fmt.Errorf("serve the verified packaged UI: %w", serveErr))
		}
		if result.err != nil {
			return fmt.Errorf("wait for packaged UI exit: %w", result.err)
		}
		if result.exitCode != 0 {
			return fmt.Errorf("packaged UI exited with code %d", result.exitCode)
		}
		return nil
	case serveErr := <-serveResult:
		if serveErr != nil && !errors.Is(serveErr, context.Canceled) {
			stopErr := terminatePackagedUI(process, 1)
			return errors.Join(fmt.Errorf("serve the verified packaged UI: %w", serveErr), stopErr)
		}
		waitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		exitCode, waitErr := process.Wait(waitCtx)
		if waitErr != nil {
			stopErr := terminatePackagedUI(process, 1)
			return errors.Join(fmt.Errorf("packaged UI pipe closed while the app was still running: %w", waitErr), stopErr)
		}
		if exitCode != 0 {
			return fmt.Errorf("packaged UI exited with code %d", exitCode)
		}
		return nil
	case <-ctx.Done():
		terminateErr := process.Terminate(0xc000013a)
		waitCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, waitErr := process.Wait(waitCtx)
		serveErr := <-serveResult
		if serveErr != nil && !errors.Is(serveErr, context.Canceled) {
			serveErr = fmt.Errorf("stop verified UI pipe after broker cancellation: %w", serveErr)
		}
		return errors.Join(terminateErr, waitErr, serveErr)
	}
}

func newPackagedBrokerHandler(packageFamily string) (http.Handler, func(), error) {
	serviceTarget, err := url.Parse("http://127.0.0.1:8787")
	if err != nil {
		return nil, nil, fmt.Errorf("parse protected service HTTP target: %w", err)
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return windowsisolation.DialProductServicePipe(ctx, packageFamily)
		},
		MaxIdleConns:          2,
		MaxIdleConnsPerHost:   1,
		IdleConnTimeout:       30 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
	}
	proxy := httputil.NewSingleHostReverseProxy(serviceTarget)
	proxy.Transport = transport
	defaultDirector := proxy.Director
	proxy.Director = func(request *http.Request) {
		defaultDirector(request)
		request.Host = "127.0.0.1:8787"
		request.RemoteAddr = "127.0.0.1:8787"
		request.Header.Del("X-Forwarded-For")
		request.Header.Del("X-Forwarded-Host")
		request.Header.Del("X-Forwarded-Proto")
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, _ error) {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "BHG protected service is unavailable", http.StatusServiceUnavailable)
	}
	uiHandler := ui.Handler()
	handler := http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if strings.HasPrefix(request.URL.Path, "/api/") || request.URL.Path == "/healthz" {
			if _, ok := verifiedtransport.PackagePipeClientFromContext(request.Context()); !ok {
				http.Error(w, "BHG UI client identity is not verified", http.StatusForbidden)
				return
			}
			proxy.ServeHTTP(w, request)
			return
		}
		uiHandler.ServeHTTP(w, request)
	})
	return handler, transport.CloseIdleConnections, nil
}

func terminatePackagedUI(process *windowsisolation.AppContainerProcess, exitCode uint32) error {
	terminateErr := process.Terminate(exitCode)
	waitCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, waitErr := process.Wait(waitCtx)
	return errors.Join(terminateErr, waitErr)
}

type packagedProcessResult struct {
	exitCode uint32
	err      error
}
