//go:build windows

package winprobe

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	createRestrictedTokenDisableMaxPrivilege = 0x00000001
	createRestrictedTokenLuaToken            = 0x00000004
	mediumIntegrityLevelRID                  = 0x00002000
	highIntegrityLevelRID                    = 0x00003000
	errorNoSuchLogonSession                  = 1312
)

const (
	tokenElevationTypeDefault = 1
	tokenElevationTypeFull    = 2
	tokenElevationTypeLimited = 3
)

// The source handle needs duplicate/query/assign for restricted child creation,
// query/impersonate for the thread probe, and adjust-default only so the
// no-linked-token experiment can lower the disposable derived token's IL.
const restrictedProbeTokenAccess = windows.TOKEN_ASSIGN_PRIMARY |
	windows.TOKEN_DUPLICATE |
	windows.TOKEN_IMPERSONATE |
	windows.TOKEN_QUERY |
	windows.TOKEN_ADJUST_DEFAULT

var (
	advapi32                         = windows.NewLazySystemDLL("advapi32.dll")
	createRestrictedTokenProcedure   = advapi32.NewProc("CreateRestrictedToken")
	impersonateLoggedOnUserProcedure = advapi32.NewProc("ImpersonateLoggedOnUser")
)

// RestrictedSameUserIdentity describes the token used by one bounded access
// probe. It is diagnostic evidence, not a production identity primitive.
type RestrictedSameUserIdentity struct {
	UserSID                      string           `json:"user_sid"`
	SameUser                     bool             `json:"same_user"`
	SourceTokenAccessMask        uint32           `json:"source_token_access_mask"`
	SourceTokenWasElevated       bool             `json:"source_token_was_elevated"`
	SourceTokenElevationType     uint32           `json:"source_token_elevation_type"`
	SourceTokenIntegrityLevelRID uint32           `json:"source_token_integrity_level_rid"`
	SourceTokenWasLinked         bool             `json:"source_token_was_linked"`
	LinkedTokenQueryError        string           `json:"linked_token_query_error,omitempty"`
	LinkedTokenQueryErrorCode    uint32           `json:"linked_token_query_error_code,omitempty"`
	TokenElevationType           uint32           `json:"token_elevation_type"`
	TokenIntegrityLevelRID       uint32           `json:"token_integrity_level_rid"`
	AdministratorsPresent        bool             `json:"administrators_group_present"`
	AdministratorsDenyOnly       bool             `json:"administrators_group_deny_only"`
	TokenElevated                bool             `json:"token_elevated"`
	TokenGroups                  []TokenGroup     `json:"token_groups"`
	TokenPrivileges              []TokenPrivilege `json:"token_privileges_luid_and_attributes"`
}

// WithRestrictedSameUserToken runs one synthetic access probe under a
// restricted token derived from the current process. The token preserves the
// current user SID, disables Administrators membership when present, and
// removes privileges except SeChangeNotifyPrivilege. It does not request the
// additional LUA_TOKEN restricting-SID pass. The OS thread
// stays locked until RevertToSelf succeeds; the callback must not enter product
// request handling or retain the impersonated context.
func WithRestrictedSameUserToken(probe func(RestrictedSameUserIdentity) error) (retErr error) {
	if probe == nil {
		return fmt.Errorf("restricted-token probe is required")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	restrictedToken, identity, err := CreateRestrictedSameUserPrimaryToken()
	if err != nil {
		return err
	}
	defer func() {
		if err := restrictedToken.Close(); err != nil {
			retErr = errors.Join(retErr, fmt.Errorf("close restricted same-user token: %w", err))
		}
	}()

	if err := impersonateToken(restrictedToken); err != nil {
		return err
	}
	impersonating := true
	defer func() {
		if impersonating {
			if err := windows.RevertToSelf(); err != nil {
				retErr = errors.Join(retErr, fmt.Errorf("RevertToSelf after restricted-token probe: %w", err))
			}
		}
	}()
	threadUser, err := windows.GetCurrentThreadEffectiveToken().GetTokenUser()
	if err != nil {
		return fmt.Errorf("verify effective restricted thread identity: %w", err)
	}
	if !strings.EqualFold(threadUser.User.Sid.String(), identity.UserSID) {
		return fmt.Errorf("effective thread user SID %q differs from restricted token SID %q", threadUser.User.Sid.String(), identity.UserSID)
	}
	retErr = probe(identity)
	if err := windows.RevertToSelf(); err != nil {
		return errors.Join(retErr, fmt.Errorf("RevertToSelf after restricted-token probe: %w", err))
	}
	impersonating = false
	return retErr
}

// CreateRestrictedSameUserPrimaryToken returns a primary token suitable for
// starting a separate, non-elevated peer process. If an elevated controller
// has a linked limited token, the probe uses it. If Windows reports that no
// linked token exists, the probe derives a candidate from the same user's
// current token, then lowers that disposable token to medium integrity. The
// candidate is returned only after its user SID, elevation, integrity,
// Administrators group, and privilege profile have been inspected. It
// deliberately does not request LUA_TOKEN so the child exercises the
// same-user ACL view without an additional restricting-SID access check.
func CreateRestrictedSameUserPrimaryToken() (result windows.Token, identity RestrictedSameUserIdentity, retErr error) {
	return createRestrictedSameUserPrimaryToken(0)
}

func createRestrictedSameUserPrimaryToken(additionalFlags uint32) (result windows.Token, identity RestrictedSameUserIdentity, retErr error) {
	current := windows.GetCurrentProcessToken()
	currentUser, err := current.GetTokenUser()
	if err != nil {
		return 0, identity, fmt.Errorf("query current process user SID: %w", err)
	}
	currentSID := currentUser.User.Sid.String()
	adminSID, err := windows.StringToSid("S-1-5-32-544")
	if err != nil {
		return 0, identity, fmt.Errorf("parse built-in Administrators SID: %w", err)
	}
	processToken, err := openProcessTokenForRestriction()
	if err != nil {
		return 0, identity, err
	}
	defer processToken.Close()
	sourceTokenElevated, err := tokenIsElevated(processToken)
	if err != nil {
		return 0, identity, fmt.Errorf("query controller token elevation: %w", err)
	}
	sourceTokenElevationType, err := tokenElevationType(processToken)
	if err != nil {
		return 0, identity, fmt.Errorf("query controller token elevation type: %w", err)
	}
	sourceTokenIntegrityLevelRID, err := tokenIntegrityLevelRID(processToken)
	if err != nil {
		return 0, identity, fmt.Errorf("query controller token integrity level: %w", err)
	}
	identity = RestrictedSameUserIdentity{
		UserSID:                      currentSID,
		SourceTokenAccessMask:        restrictedProbeTokenAccess,
		SourceTokenWasElevated:       sourceTokenElevated,
		SourceTokenElevationType:     sourceTokenElevationType,
		SourceTokenIntegrityLevelRID: sourceTokenIntegrityLevelRID,
	}
	sourceToken := processToken
	sourceTokenWasLinked := false
	deriveFromElevatedController := false
	if sourceTokenElevated {
		linkedToken, linkedErr := processToken.GetLinkedToken()
		if linkedErr != nil {
			identity.LinkedTokenQueryError = linkedErr.Error()
			identity.LinkedTokenQueryErrorCode = windowsErrorCode(linkedErr)
			if identity.LinkedTokenQueryErrorCode != errorNoSuchLogonSession {
				return 0, identity, fmt.Errorf("query linked limited token for elevated same-user process returned Win32 %d, want the bounded no-linked-session experiment code %d: %w", identity.LinkedTokenQueryErrorCode, errorNoSuchLogonSession, linkedErr)
			}
			deriveFromElevatedController = true
		} else {
			sourceToken = linkedToken
			defer sourceToken.Close()
			linkedElevated, elevationErr := tokenIsElevated(sourceToken)
			if elevationErr != nil {
				return 0, identity, fmt.Errorf("query linked same-user token elevation: %w", elevationErr)
			}
			if linkedElevated {
				return 0, identity, errors.New("linked same-user token is still elevated")
			}
			sourceTokenWasLinked = true
		}
	}

	var restrictedToken windows.Token
	disabledSIDs := []windows.SIDAndAttributes{{Sid: adminSID}}
	flags := uintptr(createRestrictedTokenDisableMaxPrivilege | additionalFlags)
	created, _, callErr := createRestrictedTokenProcedure.Call(
		uintptr(sourceToken), flags,
		uintptr(len(disabledSIDs)), uintptr(unsafe.Pointer(&disabledSIDs[0])),
		0, 0, 0, 0, uintptr(unsafe.Pointer(&restrictedToken)),
	)
	if created == 0 {
		return 0, identity, fmt.Errorf("CreateRestrictedToken(flags=0x%08x, source_token_was_linked=%t, source_access=0x%08x) failed: %w", uint32(flags), sourceTokenWasLinked, restrictedProbeTokenAccess, callErr)
	}
	defer func() {
		if retErr != nil && restrictedToken != 0 {
			if err := restrictedToken.Close(); err != nil {
				retErr = errors.Join(retErr, fmt.Errorf("close restricted token after setup failure: %w", err))
			}
		}
	}()
	if deriveFromElevatedController {
		if err := lowerTokenIntegrityToMedium(restrictedToken); err != nil {
			return 0, identity, fmt.Errorf("lower same-user restricted candidate to medium integrity after linked-token query failed (Win32 %d): %w", identity.LinkedTokenQueryErrorCode, err)
		}
	}

	restrictedUser, err := restrictedToken.GetTokenUser()
	if err != nil {
		return 0, identity, fmt.Errorf("query restricted token user SID: %w", err)
	}
	identity.UserSID = restrictedUser.User.Sid.String()
	identity.SameUser = strings.EqualFold(restrictedUser.User.Sid.String(), currentSID)
	identity.SourceTokenWasLinked = sourceTokenWasLinked
	identity.TokenElevated, err = tokenIsElevated(restrictedToken)
	if err != nil {
		return 0, identity, fmt.Errorf("query restricted same-user token elevation: %w", err)
	}
	identity.TokenElevationType, err = tokenElevationType(restrictedToken)
	if err != nil {
		return 0, identity, fmt.Errorf("query restricted same-user token elevation type: %w", err)
	}
	if err := validateRestrictedPeerElevationType(identity.TokenElevationType); err != nil {
		return 0, identity, err
	}
	identity.TokenIntegrityLevelRID, err = tokenIntegrityLevelRID(restrictedToken)
	if err != nil {
		return 0, identity, fmt.Errorf("query restricted same-user token integrity level: %w", err)
	}
	if !identity.SameUser {
		return 0, identity, fmt.Errorf("restricted token user SID %q differs from current process SID %q", identity.UserSID, currentSID)
	}
	if identity.TokenElevated {
		return 0, identity, fmt.Errorf("restricted same-user token remains elevated (source_type=%s/%d, derived_type=%s/%d, linked_error_code=%d)", tokenElevationTypeName(identity.SourceTokenElevationType), identity.SourceTokenElevationType, tokenElevationTypeName(identity.TokenElevationType), identity.TokenElevationType, identity.LinkedTokenQueryErrorCode)
	}
	if identity.TokenIntegrityLevelRID != mediumIntegrityLevelRID {
		return 0, identity, fmt.Errorf("restricted same-user token integrity RID = 0x%08x, want medium 0x%08x", identity.TokenIntegrityLevelRID, mediumIntegrityLevelRID)
	}
	groups, err := restrictedToken.GetTokenGroups()
	if err != nil {
		return 0, identity, fmt.Errorf("query restricted token groups: %w", err)
	}
	identity.TokenGroups = make([]TokenGroup, 0, len(groups.AllGroups()))
	for _, group := range groups.AllGroups() {
		identity.TokenGroups = append(identity.TokenGroups, TokenGroup{SID: group.Sid.String(), Attributes: group.Attributes})
		if !group.Sid.Equals(adminSID) {
			continue
		}
		identity.AdministratorsPresent = true
		identity.AdministratorsDenyOnly = group.Attributes&windows.SE_GROUP_USE_FOR_DENY_ONLY != 0 && group.Attributes&windows.SE_GROUP_ENABLED == 0
	}
	if identity.AdministratorsPresent && !identity.AdministratorsDenyOnly {
		return 0, identity, fmt.Errorf("restricted token still has enabled Administrators membership")
	}
	identity.TokenPrivileges, err = tokenPrivileges(restrictedToken)
	if err != nil {
		return 0, identity, fmt.Errorf("query restricted token privileges: %w", err)
	}
	return restrictedToken, identity, nil
}

func openProcessTokenForRestriction() (windows.Token, error) {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), restrictedProbeTokenAccess, &token); err != nil {
		return 0, fmt.Errorf("OpenProcessToken(access=0x%08x) for restricted probe: %w", restrictedProbeTokenAccess, err)
	}
	return token, nil
}

func tokenIsElevated(token windows.Token) (bool, error) {
	var elevation uint32
	var returned uint32
	if err := windows.GetTokenInformation(token, windows.TokenElevation, (*byte)(unsafe.Pointer(&elevation)), uint32(unsafe.Sizeof(elevation)), &returned); err != nil {
		return false, err
	}
	if returned != uint32(unsafe.Sizeof(elevation)) {
		return false, fmt.Errorf("TokenElevation returned %d bytes, want %d", returned, unsafe.Sizeof(elevation))
	}
	return elevation != 0, nil
}

func tokenElevationType(token windows.Token) (uint32, error) {
	var elevationType uint32
	var returned uint32
	if err := windows.GetTokenInformation(token, windows.TokenElevationType, (*byte)(unsafe.Pointer(&elevationType)), uint32(unsafe.Sizeof(elevationType)), &returned); err != nil {
		return 0, err
	}
	if returned != uint32(unsafe.Sizeof(elevationType)) {
		return 0, fmt.Errorf("TokenElevationType returned %d bytes, want %d", returned, unsafe.Sizeof(elevationType))
	}
	return elevationType, nil
}

func tokenIntegrityLevelRID(token windows.Token) (uint32, error) {
	buffer := make([]byte, 256)
	var returned uint32
	if err := windows.GetTokenInformation(token, windows.TokenIntegrityLevel, &buffer[0], uint32(len(buffer)), &returned); err != nil {
		return 0, err
	}
	if returned < uint32(unsafe.Sizeof(windows.Tokenmandatorylabel{})) {
		return 0, fmt.Errorf("TokenIntegrityLevel returned only %d bytes", returned)
	}
	label := (*windows.Tokenmandatorylabel)(unsafe.Pointer(&buffer[0]))
	if label.Label.Sid == nil {
		return 0, errors.New("TokenIntegrityLevel returned a nil SID")
	}
	count := label.Label.Sid.SubAuthorityCount()
	if count == 0 {
		return 0, errors.New("TokenIntegrityLevel SID has no sub-authority")
	}
	rid := label.Label.Sid.SubAuthority(uint32(count - 1))
	runtime.KeepAlive(buffer)
	return rid, nil
}

func lowerTokenIntegrityToMedium(token windows.Token) error {
	mediumSID, err := windows.StringToSid("S-1-16-8192")
	if err != nil {
		return fmt.Errorf("parse medium integrity SID: %w", err)
	}
	label := windows.Tokenmandatorylabel{Label: windows.SIDAndAttributes{Sid: mediumSID, Attributes: windows.SE_GROUP_INTEGRITY}}
	if err := windows.SetTokenInformation(token, windows.TokenIntegrityLevel, (*byte)(unsafe.Pointer(&label)), label.Size()); err != nil {
		return err
	}
	runtime.KeepAlive(mediumSID)
	return nil
}

func tokenElevationTypeName(elevationType uint32) string {
	switch elevationType {
	case tokenElevationTypeDefault:
		return "default-no-linked-token"
	case tokenElevationTypeFull:
		return "full"
	case tokenElevationTypeLimited:
		return "limited"
	default:
		return "unknown"
	}
}

func validateRestrictedPeerElevationType(elevationType uint32) error {
	switch elevationType {
	case tokenElevationTypeDefault, tokenElevationTypeLimited:
		return nil
	case tokenElevationTypeFull:
		return fmt.Errorf("restricted same-user token has forbidden full elevation type %d", elevationType)
	default:
		return fmt.Errorf("restricted same-user token has unknown elevation type %d", elevationType)
	}
}

func windowsErrorCode(err error) uint32 {
	var errno windows.Errno
	if errors.As(err, &errno) {
		return uint32(errno)
	}
	return 0
}

func impersonateToken(token windows.Token) error {
	r1, _, callErr := impersonateLoggedOnUserProcedure.Call(uintptr(token))
	if r1 == 0 {
		return fmt.Errorf("ImpersonateLoggedOnUser failed: %w", callErr)
	}
	return nil
}
