# F05 synthetic draft challenge revoked credential denial

## Identity and setup

- Integration branch: `codex/gmail-adapter-integration-20261104`
- Test commit: `2cee3b44` (`test(api): revoke exact owner credential during draft challenge`)
- Test: `TestSyntheticDraftApprovalChallengeDiesWhenOwnerCredentialIsRevoked`
- Build tag: `bhg_synthetic_integration`
- Data: synthetic WebAuthn credential, synthetic owner store, and synthetic draft only.

## Behavior and result

The API test enrolls one protocol-valid software credential, creates an exact pending draft challenge, then completes credential recovery through the service API, revoking the credential. The old assertion is submitted twice. Both requests return HTTP 409; the approval callback remains unused, and the ledger has no approval, provider attempt, result, or receipt for the operation.

Focused test passed on the integration branch:

```powershell
go test -tags=bhg_synthetic_integration -count=1 ./internal/experience/api -run '^TestSyntheticDraftApprovalChallengeDiesWhenOwnerCredentialIsRevoked$'
```

The combined focused race suite including F17 and F23 also passed; the full tagged API suite and tagged `go vet` passed on the later integration candidate.

## Qualification limits

This is a synthetic API boundary test. It does not prove physical Hello/FIDO presence, installed service authentication, same-user isolation, or provider permission. It makes no PayPal request and does not enable dispatch.
