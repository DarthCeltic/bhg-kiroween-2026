package context

import (
	"errors"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	ContextDiscoverySchemaVersion     = "bhg.context-discovery.v1"
	ContextDiscoveryMaxQueryBytes     = 240
	ContextDiscoveryMaxTerms          = 8
	ContextDiscoveryMaxSources        = 64
	ContextDiscoveryMaxScanBytes      = 16 << 20
	ContextDiscoveryMaxResults        = 20
	ContextDiscoveryMaxSpansPerSource = 24
)

var (
	ErrContextDiscoveryInvalid  = errors.New("context discovery query or source is invalid")
	ErrContextDiscoveryTooLarge = errors.New("context discovery scan exceeds its bound")
)

// ContextDiscoverySource is one immutable source version and its exact UTF-8
// bytes. Discovery ranks lexical matches only; it does not resolve assertions.
type ContextDiscoverySource struct {
	Reference ContextSourceReference `json:"source"`
	Text      string                 `json:"-"`
}

// ContextDiscoverySpan is an exact token range in the original source bytes.
type ContextDiscoverySpan struct {
	Term      string `json:"term"`
	StartByte int    `json:"start_byte"`
	EndByte   int    `json:"end_byte"`
	Text      string `json:"text"`
}

// ContextDiscoveryCandidate contains metadata and exact matching token spans,
// never a full source body or an owner-accepted assertion value.
type ContextDiscoveryCandidate struct {
	Rank                 int                    `json:"rank"`
	Source               ContextSourceReference `json:"source"`
	MatchedTermCount     int                    `json:"matched_term_count"`
	OccurrenceCount      int                    `json:"occurrence_count"`
	ContiguousTermsMatch bool                   `json:"contiguous_terms_match"`
	Spans                []ContextDiscoverySpan `json:"spans"`
}

// ContextDiscoveryResult is explicitly a discovery result, never an
// authoritative structured assertion lookup.
type ContextDiscoveryResult struct {
	SchemaVersion              string                      `json:"schema_version"`
	Authority                  string                      `json:"authority"`
	DataBoundary               string                      `json:"data_boundary"`
	Query                      string                      `json:"query"`
	Ambiguous                  bool                        `json:"ambiguous_top_rank"`
	ScannedSources             int                         `json:"scanned_sources"`
	ScannedBytes               int                         `json:"scanned_bytes"`
	ExcludedUnextractedSources int                         `json:"excluded_unextracted_sources"`
	NoExternalSend             bool                        `json:"no_external_send"`
	Candidates                 []ContextDiscoveryCandidate `json:"candidates"`
}

type contextDiscoveryToken struct {
	text  string
	start int
	end   int
}

type contextDiscoveryScore struct {
	candidate ContextDiscoveryCandidate
}

// RankContextDiscovery returns deterministic lexical suggestions with exact
// byte spans. The score is transparent: contiguous query terms first, then
// distinct terms matched, then occurrence count. Ties remain ambiguous.
func RankContextDiscovery(query string, sources []ContextDiscoverySource, limit int) (ContextDiscoveryResult, error) {
	normalizedQuery := strings.TrimSpace(query)
	queryTerms := contextDiscoveryTokens(normalizedQuery)
	if !validContextField(query, ContextDiscoveryMaxQueryBytes) || len(queryTerms) == 0 || len(queryTerms) > ContextDiscoveryMaxTerms ||
		limit < 1 || limit > ContextDiscoveryMaxResults || len(sources) > ContextDiscoveryMaxSources {
		return ContextDiscoveryResult{}, ErrContextDiscoveryInvalid
	}

	sortedSources := append([]ContextDiscoverySource(nil), sources...)
	sort.Slice(sortedSources, func(i, j int) bool {
		return sortedSources[i].Reference.ID < sortedSources[j].Reference.ID
	})
	seenSources := make(map[string]struct{}, len(sortedSources))
	scanBytes := 0
	for _, source := range sortedSources {
		if !validContextSourceReference(source.Reference) || !validContextSourceText(source.Text, source.Reference) {
			return ContextDiscoveryResult{}, ErrContextDiscoveryInvalid
		}
		if _, exists := seenSources[source.Reference.ID]; exists {
			return ContextDiscoveryResult{}, ErrContextDiscoveryInvalid
		}
		seenSources[source.Reference.ID] = struct{}{}
		scanBytes += len(source.Text)
		if scanBytes > ContextDiscoveryMaxScanBytes {
			return ContextDiscoveryResult{}, ErrContextDiscoveryTooLarge
		}
	}

	scores := make([]contextDiscoveryScore, 0, min(limit, len(sortedSources)))
	for _, source := range sortedSources {
		candidate := scoreContextDiscoverySource(queryTerms, source)
		if candidate.MatchedTermCount == 0 {
			continue
		}
		scores = append(scores, contextDiscoveryScore{candidate: candidate})
	}
	sort.Slice(scores, func(i, j int) bool {
		left := scores[i].candidate
		right := scores[j].candidate
		if left.ContiguousTermsMatch != right.ContiguousTermsMatch {
			return left.ContiguousTermsMatch
		}
		if left.MatchedTermCount != right.MatchedTermCount {
			return left.MatchedTermCount > right.MatchedTermCount
		}
		if left.OccurrenceCount != right.OccurrenceCount {
			return left.OccurrenceCount > right.OccurrenceCount
		}
		return left.Source.ID < right.Source.ID
	})

	ambiguous := len(scores) > 1 && sameContextDiscoveryRank(scores[0].candidate, scores[1].candidate)
	if len(scores) > limit {
		scores = scores[:limit]
	}
	candidates := make([]ContextDiscoveryCandidate, 0, len(scores))
	for index, score := range scores {
		score.candidate.Rank = index + 1
		candidates = append(candidates, score.candidate)
	}
	return ContextDiscoveryResult{
		SchemaVersion:  ContextDiscoverySchemaVersion,
		Authority:      "discovery_only",
		DataBoundary:   "process_session_only",
		Query:          query,
		Ambiguous:      ambiguous,
		ScannedSources: len(sortedSources),
		ScannedBytes:   scanBytes,
		NoExternalSend: true,
		Candidates:     candidates,
	}, nil
}

func scoreContextDiscoverySource(queryTerms []contextDiscoveryToken, source ContextDiscoverySource) ContextDiscoveryCandidate {
	matchedTerms := make(map[string]struct{}, len(queryTerms))
	spans := make([]ContextDiscoverySpan, 0, ContextDiscoveryMaxSpansPerSource)
	window := make([]contextDiscoveryToken, 0, len(queryTerms))
	occurrences := 0
	contiguousTermsMatch := false

	for offset := 0; ; {
		token, nextOffset, ok := nextContextDiscoveryToken(source.Text, offset)
		if !ok {
			break
		}
		offset = nextOffset
		window = append(window, token)
		if len(window) > len(queryTerms) {
			window = window[1:]
		}
		matched := false
		for _, term := range queryTerms {
			if !strings.EqualFold(token.text, term.text) {
				continue
			}
			matchedTerms[strings.ToLower(term.text)] = struct{}{}
			matched = true
			break
		}
		if matched {
			occurrences++
			if len(spans) < ContextDiscoveryMaxSpansPerSource {
				spans = append(spans, ContextDiscoverySpan{
					Term: token.text, StartByte: token.start, EndByte: token.end,
					Text: source.Text[token.start:token.end],
				})
			}
		}
		if len(window) == len(queryTerms) {
			matches := true
			for index, term := range queryTerms {
				if !strings.EqualFold(window[index].text, term.text) {
					matches = false
					break
				}
			}
			contiguousTermsMatch = contiguousTermsMatch || matches
		}
	}
	sort.Slice(spans, func(i, j int) bool {
		if spans[i].StartByte != spans[j].StartByte {
			return spans[i].StartByte < spans[j].StartByte
		}
		return spans[i].EndByte < spans[j].EndByte
	})
	return ContextDiscoveryCandidate{
		Source: source.Reference, MatchedTermCount: len(matchedTerms), OccurrenceCount: occurrences,
		ContiguousTermsMatch: contiguousTermsMatch, Spans: spans,
	}
}

func nextContextDiscoveryToken(value string, offset int) (contextDiscoveryToken, int, bool) {
	for offset < len(value) {
		character, size := utf8.DecodeRuneInString(value[offset:])
		if unicode.IsLetter(character) || unicode.IsNumber(character) {
			start := offset
			offset += size
			for offset < len(value) {
				nextCharacter, nextSize := utf8.DecodeRuneInString(value[offset:])
				if !unicode.IsLetter(nextCharacter) && !unicode.IsNumber(nextCharacter) {
					break
				}
				offset += nextSize
			}
			return contextDiscoveryToken{text: value[start:offset], start: start, end: offset}, offset, true
		}
		offset += size
	}
	return contextDiscoveryToken{}, len(value), false
}

func contextDiscoveryTokens(value string) []contextDiscoveryToken {
	tokens := make([]contextDiscoveryToken, 0, strings.Count(value, " ")+1)
	start := -1
	for byteIndex, character := range value {
		isToken := unicode.IsLetter(character) || unicode.IsNumber(character)
		if isToken {
			if start < 0 {
				start = byteIndex
			}
			continue
		}
		if start >= 0 {
			tokens = append(tokens, contextDiscoveryToken{text: value[start:byteIndex], start: start, end: byteIndex})
			start = -1
		}
	}
	if start >= 0 {
		tokens = append(tokens, contextDiscoveryToken{text: value[start:], start: start, end: len(value)})
	}
	return tokens
}

func sameContextDiscoveryRank(left, right ContextDiscoveryCandidate) bool {
	return left.ContiguousTermsMatch == right.ContiguousTermsMatch &&
		left.MatchedTermCount == right.MatchedTermCount && left.OccurrenceCount == right.OccurrenceCount
}
