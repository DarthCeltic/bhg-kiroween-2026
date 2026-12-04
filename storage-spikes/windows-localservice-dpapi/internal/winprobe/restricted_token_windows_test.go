//go:build windows

package winprobe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestRestrictedSameUserTokenPreservesIdentityAndRevertsOnError(t *testing.T) {
	current, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatalf("query current process identity: %v", err)
	}
	wantSID := current.User.Sid.String()
	probeErr := errors.New("synthetic restricted-token probe failure")
	var observed RestrictedSameUserIdentity
	err = WithRestrictedSameUserToken(func(identity RestrictedSameUserIdentity) error {
		observed = identity
		threadUser, err := windows.GetCurrentThreadEffectiveToken().GetTokenUser()
		if err != nil {
			t.Fatalf("query impersonated thread identity: %v", err)
		}
		if !strings.EqualFold(threadUser.User.Sid.String(), wantSID) {
			t.Fatalf("restricted thread SID = %q, want original user SID %q", threadUser.User.Sid.String(), wantSID)
		}
		if !identity.SameUser || !strings.EqualFold(identity.UserSID, wantSID) {
			t.Fatalf("restricted token identity = %+v, want same user %q", identity, wantSID)
		}
		if identity.AdministratorsPresent && !identity.AdministratorsDenyOnly {
			t.Fatalf("restricted token retains enabled Administrators group: %+v", identity)
		}
		return probeErr
	})
	if !errors.Is(err, probeErr) {
		t.Fatalf("restricted-token callback error = %v, want callback error %v", err, probeErr)
	}
	if !observed.SameUser || !strings.EqualFold(observed.UserSID, wantSID) {
		t.Fatalf("observed restricted token identity = %+v, want original user %q", observed, wantSID)
	}
	currentAfter, err := windows.GetCurrentThreadEffectiveToken().GetTokenUser()
	if err != nil {
		t.Fatalf("query thread identity after restricted probe: %v", err)
	}
	if !strings.EqualFold(currentAfter.User.Sid.String(), wantSID) {
		t.Fatalf("thread identity after callback error = %q, want reverted original SID %q", currentAfter.User.Sid.String(), wantSID)
	}
}

func TestLowerTokenIntegrityToMediumChangesOnlyDisposableRestrictedToken(t *testing.T) {
	processIntegrity, err := tokenIntegrityLevelRID(windows.GetCurrentProcessToken())
	if err != nil {
		t.Fatalf("query current process integrity level: %v", err)
	}
	token, identity, err := createRestrictedSameUserPrimaryToken(0)
	if err != nil {
		t.Fatalf("create disposable restricted token for medium-integrity setter check: identity=%+v error=%v", identity, err)
	}
	defer token.Close()
	if err := validateRestrictedPeerElevationType(identity.TokenElevationType); err != nil {
		t.Fatalf("constructor returned a peer token with an invalid elevation type: identity=%+v error=%v", identity, err)
	}
	if err := lowerTokenIntegrityToMedium(token); err != nil {
		t.Fatalf("lower disposable restricted token to medium integrity: %v", err)
	}
	tokenIntegrity, err := tokenIntegrityLevelRID(token)
	if err != nil {
		t.Fatalf("query disposable token integrity after setter: %v", err)
	}
	if tokenIntegrity != mediumIntegrityLevelRID {
		t.Fatalf("disposable restricted token integrity = 0x%08x, want medium 0x%08x", tokenIntegrity, mediumIntegrityLevelRID)
	}
	processIntegrityAfter, err := tokenIntegrityLevelRID(windows.GetCurrentProcessToken())
	if err != nil {
		t.Fatalf("query current process integrity after setter: %v", err)
	}
	if processIntegrityAfter != processIntegrity {
		t.Fatalf("current process integrity after changing disposable token = 0x%08x, want unchanged 0x%08x", processIntegrityAfter, processIntegrity)
	}
}

func TestValidateRestrictedPeerElevationTypeAllowsOnlyDefaultOrLimited(t *testing.T) {
	tests := []struct {
		name          string
		elevationType uint32
		wantError     bool
	}{
		{name: "default without linked token", elevationType: tokenElevationTypeDefault},
		{name: "limited", elevationType: tokenElevationTypeLimited},
		{name: "full is forbidden", elevationType: tokenElevationTypeFull, wantError: true},
		{name: "unknown zero is forbidden", elevationType: 0, wantError: true},
		{name: "unknown future value is forbidden", elevationType: 99, wantError: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateRestrictedPeerElevationType(test.elevationType)
			if test.wantError && err == nil {
				t.Fatalf("validateRestrictedPeerElevationType(%d) error = nil, want rejection", test.elevationType)
			}
			if !test.wantError && err != nil {
				t.Fatalf("validateRestrictedPeerElevationType(%d) error = %v, want nil", test.elevationType, err)
			}
		})
	}
}

func TestHostedNoLinkedTokenOutcomeIsInconclusiveOnlyForObservedFailure(t *testing.T) {
	base := RestrictedSameUserIdentity{
		SameUser:                     true,
		SourceTokenWasElevated:       true,
		SourceTokenElevationType:     tokenElevationTypeDefault,
		SourceTokenIntegrityLevelRID: highIntegrityLevelRID,
		LinkedTokenQueryErrorCode:    errorNoSuchLogonSession,
		TokenElevationType:           tokenElevationTypeDefault,
		TokenIntegrityLevelRID:       mediumIntegrityLevelRID,
		TokenElevated:                true,
	}
	tests := []struct {
		name             string
		candidate        *RestrictedSameUserIdentity
		luaExitCode      string
		wantInconclusive bool
	}{
		{name: "observed hosted runner failure", candidate: &base, luaExitCode: "0xc0000142", wantInconclusive: true},
		{name: "different logon error", candidate: mutateTokenIdentity(base, func(identity *RestrictedSameUserIdentity) { identity.LinkedTokenQueryErrorCode++ }), luaExitCode: "0xc0000142"},
		{name: "different child failure", candidate: &base, luaExitCode: "0xc0000005"},
		{name: "candidate not elevated", candidate: mutateTokenIdentity(base, func(identity *RestrictedSameUserIdentity) { identity.TokenElevated = false }), luaExitCode: "0xc0000142"},
		{name: "source elevation type differs", candidate: mutateTokenIdentity(base, func(identity *RestrictedSameUserIdentity) { identity.SourceTokenElevationType = tokenElevationTypeFull }), luaExitCode: "0xc0000142"},
		{name: "different source integrity", candidate: mutateTokenIdentity(base, func(identity *RestrictedSameUserIdentity) {
			identity.SourceTokenIntegrityLevelRID = mediumIntegrityLevelRID
		}), luaExitCode: "0xc0000142"},
		{name: "nil identity", candidate: nil, luaExitCode: "0xc0000142"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := isHostedNoLinkedTokenInconclusive(test.candidate, test.luaExitCode); got != test.wantInconclusive {
				t.Fatalf("isHostedNoLinkedTokenInconclusive() = %t, want %t", got, test.wantInconclusive)
			}
		})
	}
}

func mutateTokenIdentity(identity RestrictedSameUserIdentity, mutate func(*RestrictedSameUserIdentity)) *RestrictedSameUserIdentity {
	mutate(&identity)
	return &identity
}

func TestRestrictedSameUserTokenLaunchesNonElevatedChild(t *testing.T) {
	const childMarker = "BHG_RESTRICTED_TOKEN_CHILD="
	if os.Getenv("BHG_RESTRICTED_TOKEN_CHILD") == "1" {
		report, err := currentTestProcessTokenReport()
		if err != nil {
			t.Fatalf("read restricted child token identity: %v", err)
		}
		encoded, err := json.Marshal(report)
		if err != nil {
			t.Fatalf("encode restricted child token identity: %v", err)
		}
		fmt.Printf("%s%s\n", childMarker, encoded)
		return
	}

	currentUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatalf("query current process user SID: %v", err)
	}
	expectedUserSID := currentUser.User.Sid.String()
	var filteredCandidate *RestrictedSameUserIdentity
	var filteredCandidateError string
	var luaTokenChildExitCode string
	variants := []struct {
		name            string
		additionalFlags uint32
		mustLaunch      bool
	}{
		{name: "filtered non-elevated peer", mustLaunch: true},
		{name: "LUA-token diagnostic control", additionalFlags: createRestrictedTokenLuaToken},
	}
	for _, variant := range variants {
		t.Run(variant.name, func(t *testing.T) {
			token, parentIdentity, err := createRestrictedSameUserPrimaryToken(variant.additionalFlags)
			if err != nil {
				t.Logf("restricted-token creation evidence: %+v", parentIdentity)
				if variant.mustLaunch {
					candidate := parentIdentity
					filteredCandidate = &candidate
					filteredCandidateError = err.Error()
					t.Fatalf("CreateRestrictedToken(flags=0x%08x) = %v, want a non-elevated same-user primary token", createRestrictedTokenDisableMaxPrivilege|variant.additionalFlags, err)
				}
				t.Logf("CreateRestrictedToken(flags=0x%08x) diagnostic control failed: %T: %v", createRestrictedTokenDisableMaxPrivilege|variant.additionalFlags, err, err)
				return
			}
			defer token.Close()
			if !parentIdentity.SameUser {
				t.Fatalf("CreateRestrictedToken(flags=0x%08x) identity = %+v, want same user as the current process", createRestrictedTokenDisableMaxPrivilege|variant.additionalFlags, parentIdentity)
			}
			assertConstrainedPeerIdentity(t, expectedUserSID, parentIdentity.UserSID, parentIdentity.TokenElevated, parentIdentity.TokenElevationType, parentIdentity.AdministratorsPresent, parentIdentity.AdministratorsDenyOnly, parentIdentity.TokenIntegrityLevelRID)
			assertPeerPrivilegeProfile(t, parentIdentity.TokenPrivileges)

			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRestrictedSameUserTokenLaunchesNonElevatedChild$")
			command.Env = append(os.Environ(), "BHG_RESTRICTED_TOKEN_CHILD=1")
			command.SysProcAttr = &syscall.SysProcAttr{
				CreationFlags: windows.CREATE_NO_WINDOW,
				HideWindow:    true,
				Token:         syscall.Token(token),
			}
			output, launchErr := command.CombinedOutput()
			if launchErr != nil {
				failure := restrictedChildLaunchFailure(launchErr, ctx.Err())
				if variant.additionalFlags&createRestrictedTokenLuaToken != 0 && strings.Contains(failure, "exit_code=0xc0000142") {
					luaTokenChildExitCode = "0xc0000142"
				}
				if variant.mustLaunch {
					t.Fatalf("CreateProcessAsUser(flags=0x%08x, user_sid=%s, token=%+v) = %s; want child token report with the non-elevated same-user profile; output=%s", createRestrictedTokenDisableMaxPrivilege|variant.additionalFlags, parentIdentity.UserSID, parentIdentity, failure, output)
				}
				t.Logf("CreateProcessAsUser(flags=0x%08x, user_sid=%s) diagnostic control: %s; output=%s", createRestrictedTokenDisableMaxPrivilege|variant.additionalFlags, parentIdentity.UserSID, failure, output)
				return
			}

			var report childTokenReport
			for _, line := range strings.Split(string(output), "\n") {
				if !strings.HasPrefix(line, childMarker) {
					continue
				}
				if err := json.Unmarshal([]byte(strings.TrimPrefix(line, childMarker)), &report); err != nil {
					t.Fatalf("decode child token evidence %q: %v", line, err)
				}
				break
			}
			if report.UserSID == "" {
				if variant.mustLaunch {
					t.Fatalf("restricted child token evidence = %q, want a report containing the user SID", output)
				}
				t.Logf("CreateProcessAsUser(flags=0x%08x) diagnostic control returned no token report: %q", createRestrictedTokenDisableMaxPrivilege|variant.additionalFlags, output)
				return
			}
			assertConstrainedPeerIdentity(t, expectedUserSID, report.UserSID, report.TokenElevated, report.TokenElevationType, report.AdministratorsPresent, report.AdministratorsDenyOnly, report.TokenIntegrityLevelRID)
			assertPeerPrivilegeProfile(t, report.TokenPrivileges)
			t.Logf("CreateProcessAsUser(flags=0x%08x) passed: source_access=0x%08x source_elevation=%t source_elevation_type=%s/%d source_integrity=0x%08x linked_token_error_code=%d linked_token_error=%q derived_elevation_type=%s/%d child_elevation_type=%s/%d user_sid=%s elevated=%t integrity=0x%08x source_token_was_linked=%t administrators_deny_only=%t privileges=%+v", createRestrictedTokenDisableMaxPrivilege|variant.additionalFlags, parentIdentity.SourceTokenAccessMask, parentIdentity.SourceTokenWasElevated, tokenElevationTypeName(parentIdentity.SourceTokenElevationType), parentIdentity.SourceTokenElevationType, parentIdentity.SourceTokenIntegrityLevelRID, parentIdentity.LinkedTokenQueryErrorCode, parentIdentity.LinkedTokenQueryError, tokenElevationTypeName(parentIdentity.TokenElevationType), parentIdentity.TokenElevationType, tokenElevationTypeName(report.TokenElevationType), report.TokenElevationType, report.UserSID, report.TokenElevated, report.TokenIntegrityLevelRID, parentIdentity.SourceTokenWasLinked, report.AdministratorsDenyOnly, report.TokenPrivileges)
		})
	}
	if isHostedNoLinkedTokenInconclusive(filteredCandidate, luaTokenChildExitCode) {
		outcome := sameUserTokenEnvironmentOutcome{
			EvidenceKind:                   "f13-same-user-token-environment",
			Status:                         "inconclusive",
			SourceUserSID:                  filteredCandidate.UserSID,
			SourceTokenAccessMask:          filteredCandidate.SourceTokenAccessMask,
			SourceTokenWasElevated:         filteredCandidate.SourceTokenWasElevated,
			SourceTokenElevationType:       filteredCandidate.SourceTokenElevationType,
			SourceTokenIntegrityLevelRID:   filteredCandidate.SourceTokenIntegrityLevelRID,
			LinkedTokenQueryError:          filteredCandidate.LinkedTokenQueryError,
			LinkedTokenQueryErrorCode:      filteredCandidate.LinkedTokenQueryErrorCode,
			CandidateSameUser:              filteredCandidate.SameUser,
			CandidateElevationType:         filteredCandidate.TokenElevationType,
			CandidateTokenElevated:         filteredCandidate.TokenElevated,
			CandidateIntegrityLevelRID:     filteredCandidate.TokenIntegrityLevelRID,
			CandidateCreationError:         filteredCandidateError,
			LUATokenChildExitCode:          luaTokenChildExitCode,
			ServiceQualificationMayProceed: false,
			RequiredTestEnvironment:        "Run this probe under the same user SID that owns the protected test state with a supported non-elevated primary token (TokenElevationTypeDefault or TokenElevationTypeLimited, TokenIsElevated=false, medium integrity) that can start the helper. A different user SID is not equivalent same-user evidence.",
		}
		encoded, err := json.Marshal(outcome)
		if err != nil {
			t.Errorf("encode F13 same-user token environment outcome: %v", err)
			return
		}
		fmt.Printf("F13_SAME_USER_TOKEN_OUTCOME %s\n", encoded)
	}
}

type sameUserTokenEnvironmentOutcome struct {
	EvidenceKind                   string `json:"evidence_kind"`
	Status                         string `json:"status"`
	SourceUserSID                  string `json:"source_user_sid"`
	SourceTokenAccessMask          uint32 `json:"source_token_access_mask"`
	SourceTokenWasElevated         bool   `json:"source_token_was_elevated"`
	SourceTokenElevationType       uint32 `json:"source_token_elevation_type"`
	SourceTokenIntegrityLevelRID   uint32 `json:"source_token_integrity_level_rid"`
	LinkedTokenQueryError          string `json:"linked_token_query_error"`
	LinkedTokenQueryErrorCode      uint32 `json:"linked_token_query_error_code"`
	CandidateSameUser              bool   `json:"candidate_same_user"`
	CandidateElevationType         uint32 `json:"candidate_elevation_type"`
	CandidateTokenElevated         bool   `json:"candidate_token_elevated"`
	CandidateIntegrityLevelRID     uint32 `json:"candidate_integrity_level_rid"`
	CandidateCreationError         string `json:"candidate_creation_error"`
	LUATokenChildExitCode          string `json:"lua_token_child_exit_code"`
	ServiceQualificationMayProceed bool   `json:"service_qualification_may_proceed"`
	RequiredTestEnvironment        string `json:"required_test_environment"`
}

func isHostedNoLinkedTokenInconclusive(candidate *RestrictedSameUserIdentity, luaTokenChildExitCode string) bool {
	return candidate != nil &&
		candidate.SameUser &&
		candidate.SourceTokenWasElevated &&
		candidate.SourceTokenElevationType == tokenElevationTypeDefault &&
		candidate.SourceTokenIntegrityLevelRID == highIntegrityLevelRID &&
		candidate.LinkedTokenQueryErrorCode == errorNoSuchLogonSession &&
		candidate.TokenElevated &&
		candidate.TokenIntegrityLevelRID == mediumIntegrityLevelRID &&
		luaTokenChildExitCode == "0xc0000142"
}

type childTokenReport struct {
	UserSID                string           `json:"user_sid"`
	TokenElevated          bool             `json:"token_elevated"`
	TokenElevationType     uint32           `json:"token_elevation_type"`
	TokenIntegrityLevelRID uint32           `json:"token_integrity_level_rid"`
	AdministratorsPresent  bool             `json:"administrators_group_present"`
	AdministratorsDenyOnly bool             `json:"administrators_group_deny_only"`
	TokenPrivileges        []TokenPrivilege `json:"token_privileges_luid_and_attributes"`
}

func assertConstrainedPeerIdentity(t *testing.T, expectedSID, actualSID string, elevated bool, elevationType uint32, administratorsPresent, administratorsDenyOnly bool, integrityLevelRID uint32) {
	t.Helper()
	if !strings.EqualFold(actualSID, expectedSID) {
		t.Fatalf("restricted peer SID = %q, want same user SID %q", actualSID, expectedSID)
	}
	if elevated {
		t.Fatalf("restricted peer token for SID %q remains elevated, want a non-elevated token", actualSID)
	}
	if err := validateRestrictedPeerElevationType(elevationType); err != nil {
		t.Fatalf("restricted peer token for SID %q has invalid elevation type: %v", actualSID, err)
	}
	if integrityLevelRID != mediumIntegrityLevelRID {
		t.Fatalf("restricted peer token integrity level = 0x%08x, want medium 0x%08x", integrityLevelRID, mediumIntegrityLevelRID)
	}
	if administratorsPresent && !administratorsDenyOnly {
		t.Fatalf("restricted peer retains an enabled Administrators group: present=%t deny_only=%t", administratorsPresent, administratorsDenyOnly)
	}
}

func currentTestProcessTokenReport() (childTokenReport, error) {
	token := windows.GetCurrentProcessToken()
	user, err := token.GetTokenUser()
	if err != nil {
		return childTokenReport{}, fmt.Errorf("query token user SID: %w", err)
	}
	groups, err := token.GetTokenGroups()
	if err != nil {
		return childTokenReport{}, fmt.Errorf("query token groups: %w", err)
	}
	report := childTokenReport{UserSID: user.User.Sid.String()}
	report.TokenElevated, err = tokenIsElevated(token)
	if err != nil {
		return childTokenReport{}, fmt.Errorf("query token elevation: %w", err)
	}
	report.TokenElevationType, err = tokenElevationType(token)
	if err != nil {
		return childTokenReport{}, fmt.Errorf("query token elevation type: %w", err)
	}
	report.TokenIntegrityLevelRID, err = tokenIntegrityLevelRID(token)
	if err != nil {
		return childTokenReport{}, fmt.Errorf("query token integrity level: %w", err)
	}
	adminSID, err := windows.StringToSid("S-1-5-32-544")
	if err != nil {
		return childTokenReport{}, fmt.Errorf("parse Administrators SID: %w", err)
	}
	for _, group := range groups.AllGroups() {
		if !group.Sid.Equals(adminSID) {
			continue
		}
		report.AdministratorsPresent = true
		report.AdministratorsDenyOnly = group.Attributes&windows.SE_GROUP_USE_FOR_DENY_ONLY != 0 && group.Attributes&windows.SE_GROUP_ENABLED == 0
		break
	}
	report.TokenPrivileges, err = tokenPrivileges(token)
	if err != nil {
		return childTokenReport{}, fmt.Errorf("query child token privileges: %w", err)
	}
	return report, nil
}

func assertPeerPrivilegeProfile(t *testing.T, privileges []TokenPrivilege) {
	t.Helper()
	name, err := windows.UTF16PtrFromString("SeChangeNotifyPrivilege")
	if err != nil {
		t.Fatalf("UTF16PtrFromString(SeChangeNotifyPrivilege) = %v, want a valid privilege name", err)
	}
	var changeNotify windows.LUID
	if err := windows.LookupPrivilegeValue(nil, name, &changeNotify); err != nil {
		t.Fatalf("LookupPrivilegeValue(SeChangeNotifyPrivilege) = %v, want its LUID", err)
	}
	changeNotifyEnabled := false
	for _, privilege := range privileges {
		if privilege.Attributes&windows.SE_PRIVILEGE_ENABLED == 0 {
			continue
		}
		if privilege.LUIDLowPart != changeNotify.LowPart || privilege.LUIDHighPart != changeNotify.HighPart {
			t.Fatalf("enabled peer token privilege = %+v, want only SeChangeNotifyPrivilege LUID %d:%d", privilege, changeNotify.HighPart, changeNotify.LowPart)
		}
		changeNotifyEnabled = true
	}
	if !changeNotifyEnabled {
		t.Fatalf("enabled peer token privileges = %+v, want SeChangeNotifyPrivilege enabled", privileges)
	}
}

func restrictedChildLaunchFailure(err, contextErr error) string {
	if contextErr != nil {
		return fmt.Sprintf("stage=wait context_error=%T: %v launch_error=%T: %v", contextErr, contextErr, err, err)
	}
	var exitError *exec.ExitError
	if errors.As(err, &exitError) {
		return fmt.Sprintf("stage=child_exit exit_code=0x%08x", uint32(exitError.ExitCode()))
	}
	return fmt.Sprintf("stage=create_or_wait error_type=%T error=%v", err, err)
}
