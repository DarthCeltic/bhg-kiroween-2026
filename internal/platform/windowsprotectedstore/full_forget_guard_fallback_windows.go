//go:build windows && (!cgo || !bhg_sqlcipher)

package windowsprotectedstore

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
)

// requireNoPendingFullForget fails closed when this build cannot validate a
// completed full-forget receipt. The SQLCipher build uses the full journal and
// receipt verifier in full_forget_windows.go.
func requireNoPendingFullForget(ctx context.Context, root string) error {
	if ctx == nil || strings.TrimSpace(root) != root || root == "" || !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return ErrFullForgetJournalInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := verifyRestoreJournalDirectory(root); err != nil {
		return errors.Join(ErrFullForgetJournalInvalid, err)
	}
	stageExists, err := restoreJournalPathExists(filepath.Join(root, fullForgetStageName))
	if err != nil || stageExists {
		return errors.Join(ErrFullForgetJournalInvalid, err)
	}
	recordExists, err := restoreJournalPathExists(filepath.Join(root, fullForgetRecordName))
	if err != nil {
		return errors.Join(ErrFullForgetJournalInvalid, err)
	}
	if recordExists {
		return ErrFullForgetPending
	}
	return nil
}
