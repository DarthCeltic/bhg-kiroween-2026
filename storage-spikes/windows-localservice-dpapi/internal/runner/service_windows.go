//go:build windows

package runner

import (
	"time"

	"golang.org/x/sys/windows/svc"

	"github.com/DarthCeltic/brain-housing-group/storage-spikes/windows-localservice-dpapi/internal/serviceworker"
)

// ServiceHandler runs one synthetic DPAPI operation and exits so the test can
// prove recovery in a new SCM-created process after restart.
type ServiceHandler struct {
	StateDir string
}

func (h *ServiceHandler) Execute(_ []string, requests <-chan svc.ChangeRequest, statuses chan<- svc.Status) (bool, uint32) {
	statuses <- svc.Status{State: svc.StartPending, WaitHint: 5000}
	statuses <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop, WaitHint: 5000}
	done := make(chan error, 1)
	go func() {
		_, err := serviceworker.Execute(h.StateDir)
		done <- err
	}()
	var err error
	for {
		select {
		case err = <-done:
			goto finished
		case request, ok := <-requests:
			if ok {
				switch request.Cmd {
				case svc.Interrogate:
					statuses <- request.CurrentStatus
				case svc.Stop:
					statuses <- svc.Status{State: svc.StopPending, WaitHint: 1000}
				}
			}
		case <-time.After(25 * time.Millisecond):
		}
	}

finished:
	statuses <- svc.Status{State: svc.StopPending, WaitHint: 1000}
	if err != nil {
		return false, 1
	}
	return false, 0
}
