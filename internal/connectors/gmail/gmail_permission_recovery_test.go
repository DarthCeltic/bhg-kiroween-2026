package gmail

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestInsufficientPermissionRevocationRequiresFreshConsentAndRecovers(t *testing.T) {
	client, google, credentials, mailbox, _, _, _ := newAuthenticatedTestClient(t)
	page, err := client.ListThreads(context.Background(), testOwner, testSelection())
	if err != nil || len(page.Threads) != 1 {
		t.Fatalf("ListThreads(before revocation) = %#v, %v; want one synthetic thread", page, err)
	}
	captured, err := client.CaptureThread(context.Background(), testOwner, page.Threads[0].Handle)
	if err != nil || len(captured.Messages) != 1 {
		t.Fatalf("CaptureThread(before revocation) = %#v, %v; want one retained synthetic message", captured, err)
	}
	account, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil {
		t.Fatalf("LoadConnectedAccount(before revocation): %v", err)
	}
	credentialKey := credentialBinding(testOwner.OwnerID, account.Fingerprint)
	if len(credentials.raw(credentialKey)) == 0 {
		t.Fatal("connected account has no synthetic credential before revocation")
	}

	google.mu.Lock()
	google.permissionDenied = true
	google.mu.Unlock()
	if _, err := client.ListThreads(context.Background(), testOwner, testSelection()); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("ListThreads(Google insufficientPermissions) = %v, want content-free ErrPermissionDenied", err)
	} else if strings.Contains(err.Error(), captured.Messages[0].BodyText) || strings.Contains(err.Error(), "provider detail must not escape") {
		t.Fatalf("provider permission error exposed source/provider text: %v", err)
	}

	updated, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil || updated.Permission != PermissionReconsentRequired || len(credentials.raw(credentialKey)) != 0 {
		t.Fatalf("after provider revocation account=%q err=%v credential-bytes=%d; want reconsent and deleted credential", updated.Permission, err, len(credentials.raw(credentialKey)))
	}
	if mailbox.sourceCount() != 1 {
		t.Fatalf("provider permission revocation changed retained source count to %d; want exact source preserved", mailbox.sourceCount())
	}

	google.mu.Lock()
	externalCallsBeforeRetry := google.externalCalls
	google.mu.Unlock()
	if _, err := client.ListThreads(context.Background(), testOwner, testSelection()); !errors.Is(err, ErrConsentRequired) {
		t.Fatalf("ListThreads(while reconsent required) = %v, want ErrConsentRequired", err)
	}
	readback, err := client.ReadSource(context.Background(), testOwner, account.Fingerprint, captured.SourceRef)
	if err != nil || readback.SHA256 != captured.SHA256 || len(readback.Messages) != len(captured.Messages) || readback.Messages[0].BodyText != captured.Messages[0].BodyText {
		t.Fatalf("ReadSource(after provider revocation) = %#v, %v; want exact retained source review", readback, err)
	}
	google.mu.Lock()
	externalCallsAfterRetry := google.externalCalls
	google.mu.Unlock()
	if externalCallsAfterRetry != externalCallsBeforeRetry {
		t.Fatalf("provider calls after reconsent gate: %d->%d; want none", externalCallsBeforeRetry, externalCallsAfterRetry)
	}

	flow, err := client.StartConnect(context.Background(), testOwner)
	if err != nil {
		t.Fatalf("StartConnect(fresh synthetic owner consent): %v", err)
	}
	reconnected, err := client.WaitConnect(context.Background(), testOwner, flow.ID)
	if err != nil || reconnected.Permission != PermissionConnected || reconnected.Fingerprint != account.Fingerprint {
		t.Fatalf("WaitConnect(fresh synthetic owner consent) = %#v, %v; want connected same-account binding", reconnected, err)
	}

	recoveredPage, err := client.ListThreads(context.Background(), testOwner, testSelection())
	if err != nil || len(recoveredPage.Threads) != 1 {
		t.Fatalf("ListThreads(after fresh consent) = %#v, %v; want bounded provider read recovered", recoveredPage, err)
	}
	recoveredSource, err := client.CaptureThread(context.Background(), testOwner, recoveredPage.Threads[0].Handle)
	if err != nil || recoveredSource.SourceRef != captured.SourceRef || recoveredSource.SHA256 != captured.SHA256 || !recoveredSource.RetrievedAt.Equal(captured.RetrievedAt) || mailbox.sourceCount() != 1 {
		t.Fatalf("CaptureThread(after fresh consent) = %#v, %v sources=%d; want exact source deduplicated", recoveredSource, err, mailbox.sourceCount())
	}
}
