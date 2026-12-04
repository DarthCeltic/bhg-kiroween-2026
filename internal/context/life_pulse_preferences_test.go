package context

import (
	"errors"
	"strconv"
	"strings"
	"testing"
)

func TestValidateLifePulsePreferencesAcceptsWholeLifeInterests(t *testing.T) {
	preferences := LifePulsePreferences{SchemaVersion: LifePulsePreferencesSchemaVersion, Topics: []LifePulsePreferenceTopic{
		{Category: "sports", Term: "Seattle Storm"},
		{Category: "politics", Term: "City council"},
		{Category: "news", Term: "Space weather"},
		{Category: "entertainment", Term: "Film awards"},
		{Category: "other", Term: "Baking sourdough"},
	}}
	if err := ValidateLifePulsePreferences(preferences); err != nil {
		t.Fatalf("ValidateLifePulsePreferences() error = %v", err)
	}
	first, err := LifePulsePreferencesDigest(preferences)
	if err != nil || len(first) != 64 {
		t.Fatalf("LifePulsePreferencesDigest() = %q, %v; want a SHA-256 digest", first, err)
	}
	second, err := LifePulsePreferencesDigest(preferences)
	if err != nil || second != first {
		t.Fatalf("repeated preference digest = %q, %v; want deterministic digest %q", second, err, first)
	}
}

func TestValidateLifePulsePreferencesAcceptsThirtyTwoExplicitInterests(t *testing.T) {
	preferences := LifePulsePreferences{SchemaVersion: LifePulsePreferencesSchemaVersion}
	for index := 0; index < LifePulsePreferenceInterestLimit; index++ {
		preferences.Topics = append(preferences.Topics, LifePulsePreferenceTopic{
			Category: "other",
			Term:     "Synthetic owner interest " + strconv.Itoa(index+1),
		})
	}
	if err := ValidateLifePulsePreferences(preferences); err != nil {
		t.Fatalf("ValidateLifePulsePreferences(32 interests) error = %v", err)
	}
}

func TestValidateLifePulsePreferencesRejectsInvalidOrInferredData(t *testing.T) {
	valid := LifePulsePreferences{SchemaVersion: LifePulsePreferencesSchemaVersion, Topics: []LifePulsePreferenceTopic{{Category: "sports", Term: "Seattle Storm"}}}
	cases := map[string]func(*LifePulsePreferences){
		"unsupported schema": func(p *LifePulsePreferences) { p.SchemaVersion++ },
		"empty record":       func(p *LifePulsePreferences) { p.Topics = nil },
		"unsupported category": func(p *LifePulsePreferences) {
			p.Topics[0].Category = "account-balance"
		},
		"operator punctuation":      func(p *LifePulsePreferences) { p.Topics[0].Term = "Seattle + private" },
		"non-normalized whitespace": func(p *LifePulsePreferences) { p.Topics[0].Term = " Seattle Storm " },
		"duplicate phrase": func(p *LifePulsePreferences) {
			p.Topics = append(p.Topics, LifePulsePreferenceTopic{Category: "sports", Term: "seattle storm"})
		},
		"over limit": func(p *LifePulsePreferences) {
			p.Topics = make([]LifePulsePreferenceTopic, LifePulsePreferenceInterestLimit+1)
			for i := range p.Topics {
				p.Topics[i] = LifePulsePreferenceTopic{Category: "other", Term: "Interest" + strings.Repeat("x", i+1)}
			}
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			candidate := valid
			candidate.Topics = append([]LifePulsePreferenceTopic(nil), valid.Topics...)
			change(&candidate)
			if err := ValidateLifePulsePreferences(candidate); !errors.Is(err, ErrLifePulsePreferencesInvalid) {
				t.Fatalf("ValidateLifePulsePreferences() error = %v; want ErrLifePulsePreferencesInvalid", err)
			}
		})
	}
}

func TestLifePulsePreferencesOwnerBindingDoesNotExposeOwnerID(t *testing.T) {
	ownerID := "synthetic-owner-for-life-pulse-preferences"
	binding := LifePulsePreferencesOwnerBinding(ownerID)
	if binding == "" || strings.Contains(binding, ownerID) || binding == LifePulsePreferencesOwnerBinding("another-synthetic-owner") {
		t.Fatalf("LifePulsePreferencesOwnerBinding(%q) = %q; want a stable one-way distinct binding", ownerID, binding)
	}
	if LifePulsePreferencesOwnerBinding("  ") != "" {
		t.Fatal("blank owner ID produced a binding")
	}
}
