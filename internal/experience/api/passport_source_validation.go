package api

import (
	"errors"
	"unicode/utf8"
)

var errContinuitySourceChanged = errors.New("continuity source changed")

func validUTF8Boundary(value string, offset int) bool {
	if offset < 0 || offset > len(value) {
		return false
	}
	return offset == len(value) || utf8.RuneStart(value[offset])
}
