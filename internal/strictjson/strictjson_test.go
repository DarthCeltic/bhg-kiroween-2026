package strictjson

import (
	"strings"
	"testing"
)

func TestDecodeRejectsDuplicateUnknownAndTrailingValues(t *testing.T) {
	type value struct {
		Name string `json:"name"`
	}
	for _, raw := range []string{
		`{"name":"a","name":"b"}`,
		`{"name":"a","extra":true}`,
		`{"name":"a"} {"name":"b"}`,
	} {
		var decoded value
		if err := Decode([]byte(raw), &decoded); err == nil {
			t.Errorf("Decode accepted %q", raw)
		}
	}
}

func TestDecodeRejectsInvalidUTF8(t *testing.T) {
	type value struct {
		Name string `json:"name"`
	}
	var decoded value
	if err := Decode([]byte{'{', '"', 'n', 'a', 'm', 'e', '"', ':', '"', 0xff, '"', '}'}, &decoded); err == nil {
		t.Fatal("Decode accepted invalid UTF-8")
	}
}

func TestValidateRejectsDuplicateKeysAndTrailingValues(t *testing.T) {
	for _, raw := range []string{
		`{"name":"a","name":"b"}`,
		`{"outer":{"name":"a","name":"b"}}`,
		`{"a":1,"\u0061":2}`,
		`{} {}`,
	} {
		if err := Validate([]byte(raw)); err == nil {
			t.Errorf("Validate(%q) = nil, want error", raw)
		}
	}
}

func TestValidateRejectsExcessiveNesting(t *testing.T) {
	raw := strings.Repeat("[", maxNestingDepth+1) + "null" + strings.Repeat("]", maxNestingDepth+1)
	if err := Validate([]byte(raw)); err == nil {
		t.Fatal("Validate(deeply nested JSON) = nil, want configured depth error")
	}
}
