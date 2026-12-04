package windowsprotectedstore

import (
	"errors"
	"fmt"
	"io"
	"os"
)

var errRestoreQuarantineStageOwnership = errors.New("generated restore stage ownership cannot be established")

type restoreQuarantineCopyFunc func(io.Writer, io.Reader, int64) (int64, error)
type restoreQuarantineFileVerifier func(string, bool) error

func copyRestoreQuarantineStage(
	destinationPath string,
	source io.Reader,
	expectedSize int64,
	copyBytes restoreQuarantineCopyFunc,
	verifyFile restoreQuarantineFileVerifier,
) error {
	if source == nil || copyBytes == nil || verifyFile == nil || expectedSize <= 0 {
		return errors.New("copy selected encrypted backup into quarantine: invalid copy boundary")
	}
	destination, err := os.OpenFile(destinationPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create isolated restore candidate without replacement: %w", err)
	}
	createdInfo, statErr := destination.Stat()
	if statErr != nil {
		return errors.Join(fmt.Errorf("inspect newly created restore stage: %w", statErr), destination.Close())
	}

	copySize, copyErr := copyBytes(destination, source, expectedSize)
	if copyErr == nil && copySize == expectedSize {
		var extra [1]byte
		read, readErr := source.Read(extra[:])
		if read != 0 || !errors.Is(readErr, io.EOF) {
			copyErr = errors.New("selected backup changed while copying to quarantine")
		}
	} else if copyErr == nil {
		copyErr = io.ErrUnexpectedEOF
	}
	if copyErr == nil {
		copyErr = destination.Sync()
	}
	closeErr := destination.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		copyErr := fmt.Errorf("copy selected encrypted backup into quarantine: %w", err)
		return errors.Join(copyErr, removeOwnedRestoreQuarantineStage(destinationPath, createdInfo, verifyFile))
	}
	if err := verifyFile(destinationPath, false); err != nil {
		return errors.Join(err, removeOwnedRestoreQuarantineStage(destinationPath, createdInfo, verifyFile))
	}
	return nil
}

func removeOwnedRestoreQuarantineStage(path string, createdInfo os.FileInfo, verifyFile restoreQuarantineFileVerifier) error {
	if createdInfo == nil || !createdInfo.Mode().IsRegular() || verifyFile == nil {
		return fmt.Errorf("%w: cannot prove ownership of the generated restore stage", errRestoreQuarantineStageOwnership)
	}
	currentInfo, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect generated restore stage before cleanup: %w", err)
	}
	if !currentInfo.Mode().IsRegular() || !os.SameFile(createdInfo, currentInfo) {
		return fmt.Errorf("%w: generated restore stage changed before cleanup", errRestoreQuarantineStageOwnership)
	}
	if err := verifyFile(path, true); err != nil {
		return err
	}
	verifiedInfo, err := os.Lstat(path)
	if err != nil || !os.SameFile(createdInfo, verifiedInfo) {
		return errors.Join(fmt.Errorf("%w: generated restore stage changed during cleanup verification", errRestoreQuarantineStageOwnership), err)
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("remove exact failed restore stage: %w", err)
	}
	return nil
}
