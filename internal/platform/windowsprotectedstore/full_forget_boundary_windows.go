//go:build windows

package windowsprotectedstore

import "errors"

const (
	fullForgetRecordName = ".bhg-full-forget-operation.json"
	fullForgetStageName  = ".bhg-full-forget-operation.tmp"
)

var (
	ErrFullForgetPending        = errors.New("a full-forget operation is pending; backup and restore actions are blocked")
	ErrFullForgetJournalInvalid = errors.New("full-forget operation journal is unavailable or invalid")
)
