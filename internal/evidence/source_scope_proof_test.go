package evidence

import (
	"errors"
	"testing"
	"time"
)

func TestCurrentAssertionScopeProofLockSerializesRetraction(t *testing.T) {
	store := NewStore()
	content := []byte("Synthetic scope proof states the project and exact agreement.")
	source, err := store.ImportWithScope(content, "synthetic-proof.txt", "text/plain", "Synthetic Client", "project-a", "agreement-a")
	if err != nil {
		t.Fatalf("ImportWithScope: %v", err)
	}
	span, err := store.CreateSpan(source.ID, 0, len(content))
	if err != nil {
		t.Fatalf("CreateSpan: %v", err)
	}
	assertion, err := store.AcceptAssertion(AssertionInput{
		SpanID: span.ID, ProjectID: "project-a", AgreementID: "agreement-a",
		Predicate: "scope", Value: "agreement-a", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if err != nil {
		t.Fatalf("AcceptAssertion: %v", err)
	}

	entered := make(chan struct{})
	release := make(chan struct{})
	callbackDone := make(chan error, 1)
	go func() {
		callbackDone <- store.WithCurrentAcceptedAssertionScopeProof(assertion.ID, assertion.Version, time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC), func(proof CurrentAssertionScopeProof) error {
			if proof.AssertionID != assertion.ID || proof.SourceID != source.ID || proof.SpanID != span.ID || proof.ProjectID != "project-a" {
				return errors.New("scope proof did not retain the exact selected assertion/source/span")
			}
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered

	retractDone := make(chan error, 1)
	go func() {
		_, retractErr := store.RetractAssertion(assertion.ID, assertion.Version)
		retractDone <- retractErr
	}()
	select {
	case err := <-retractDone:
		t.Fatalf("Retraction completed while proof callback held the read lock: %v", err)
	case <-time.After(25 * time.Millisecond):
	}
	close(release)
	if err := <-callbackDone; err != nil {
		t.Fatalf("WithCurrentAcceptedAssertionScopeProof callback: %v", err)
	}
	if err := <-retractDone; err != nil {
		t.Fatalf("RetractAssertion after proof transaction: %v", err)
	}
	err = store.WithCurrentAcceptedAssertionScopeProof(assertion.ID, assertion.Version, time.Now().UTC(), func(CurrentAssertionScopeProof) error {
		return errors.New("retracted assertion was unexpectedly accepted as current")
	})
	if !errors.Is(err, ErrScopeProofNotCurrent) {
		t.Fatalf("scope proof after retraction = %v, want ErrScopeProofNotCurrent", err)
	}
}
