package mcp

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/scrollresearch"
)

const (
	maxMCPResearchFindingsLimit         = 20
	maxMCPResearchFindingsSnapshots     = 8
	maxMCPResearchFindingsCursorBytes   = 64
	researchFindingsCursorTTL           = 5 * time.Minute
	maxMCPResearchFindingsSnapshotBytes = maxCoreResponseBytes
)

var errInvalidResearchFindingsCursor = errors.New("BHG research findings cursor is invalid, stale, or bound to different search arguments")

type researchFindingsArgs struct {
	Scroll   string `json:"scroll,omitempty" jsonschema:"optional scroll identifier"`
	Query    string `json:"query,omitempty" jsonschema:"optional bounded text query"`
	Kind     string `json:"kind,omitempty" jsonschema:"CURRENT, ERRATUM, AMENDED, or SUPERSEDED"`
	Limit    int    `json:"limit,omitempty" jsonschema:"maximum 20 source rows; defaults to 10"`
	PageSize int    `json:"page_size,omitempty" jsonschema:"maximum rows returned per page; defaults to limit"`
	Cursor   string `json:"cursor,omitempty" jsonschema:"opaque next_cursor from the prior page; repeat the same search arguments"`
}

type researchFindingsSourceArgs struct {
	Scroll string `json:"scroll,omitempty"`
	Query  string `json:"query,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

type researchFindingsSnapshot struct {
	id              string
	requestSHA256   string
	resultSHA256    string
	result          scrollresearch.Result
	rows            []map[string]any
	rowLimit        int
	pageSize        int
	duplicates      int
	sourceTruncated bool
	createdAt       time.Time
	expiresAt       time.Time
}

type researchFindingsCursor struct {
	snapshotID    string
	requestSHA256 string
	resultSHA256  string
	offset        int
	pageSize      int
	nextToken     string
}

type researchFindingsPager struct {
	mu        sync.Mutex
	now       func() time.Time
	snapshots map[string]*researchFindingsSnapshot
	cursors   map[string]researchFindingsCursor
	order     []string
}

func newResearchFindingsPager() *researchFindingsPager {
	return &researchFindingsPager{
		now:       time.Now,
		snapshots: make(map[string]*researchFindingsSnapshot),
		cursors:   make(map[string]researchFindingsCursor),
	}
}

func (pager *researchFindingsPager) page(
	args researchFindingsArgs,
	fetch func(researchFindingsSourceArgs) (scrollresearch.Result, error),
) (scrollresearch.Result, string, error) {
	args, err := normalizeResearchFindingsArgs(args)
	if err != nil {
		return scrollresearch.Result{}, "", err
	}
	if args.Cursor != "" {
		return pager.continuePage(args)
	}
	result, err := fetch(researchFindingsSourceArgs{Scroll: args.Scroll, Query: args.Query, Kind: args.Kind, Limit: args.Limit})
	if err != nil {
		return scrollresearch.Result{}, "", err
	}
	return pager.firstPage(result, args)
}

func normalizeResearchFindingsArgs(args researchFindingsArgs) (researchFindingsArgs, error) {
	if args.Limit == 0 {
		args.Limit = 10
	}
	if args.PageSize == 0 {
		args.PageSize = args.Limit
	}
	if args.Limit < 1 || args.Limit > maxMCPResearchFindingsLimit || args.PageSize < 1 || args.PageSize > args.Limit ||
		len(args.Cursor) > maxMCPResearchFindingsCursorBytes || (args.Cursor != "" && !validResearchFindingsCursorText(args.Cursor)) {
		return researchFindingsArgs{}, scrollresearch.ErrInvalidArgs
	}
	if !validResearchFindingsSearchText(args.Scroll, 80, true) {
		return researchFindingsArgs{}, scrollresearch.ErrInvalidArgs
	}
	if !validResearchFindingsSearchText(args.Query, 240, false) ||
		(args.Kind != "" && args.Kind != "CURRENT" && args.Kind != "ERRATUM" && args.Kind != "AMENDED" && args.Kind != "SUPERSEDED") {
		return researchFindingsArgs{}, scrollresearch.ErrInvalidArgs
	}
	return args, nil
}

func validResearchFindingsSearchText(value string, maxRunes int, identifier bool) bool {
	if len([]rune(value)) > maxRunes || strings.ContainsAny(value, "\x00\r\n") {
		return false
	}
	if identifier {
		for _, character := range value {
			if !((character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z') ||
				(character >= '0' && character <= '9') || character == '-' || character == '_') {
				return false
			}
		}
	}
	return true
}

func validResearchFindingsCursorText(value string) bool {
	for _, character := range value {
		if !((character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z') ||
			(character >= '0' && character <= '9') || character == '-' || character == '_') {
			return false
		}
	}
	return value != ""
}

func (pager *researchFindingsPager) firstPage(result scrollresearch.Result, args researchFindingsArgs) (scrollresearch.Result, string, error) {
	requestSHA256, err := researchFindingsRequestDigest(args)
	if err != nil {
		return scrollresearch.Result{}, "", err
	}
	baseResult, rows, rowLimit, sourceTruncated, duplicates, resultSHA256, err := normalizeFindingsSnapshot(result, args.Limit)
	if err != nil {
		return scrollresearch.Result{}, "", err
	}
	if len(rows) == 0 {
		paged, err := buildResearchFindingsPage(baseResult, rows, rowLimit, args.PageSize, 1, 0, requestSHA256, resultSHA256, sourceTruncated, duplicates, time.Time{}, "")
		if err != nil {
			return scrollresearch.Result{}, "", err
		}
		if err := checkMCPResearchFindingsPageSize(paged); err != nil {
			return scrollresearch.Result{}, "", err
		}
		summary, err := scrollResearchFindingsSummary(paged)
		if err != nil {
			return scrollresearch.Result{}, "", err
		}
		return paged, summary, nil
	}

	now := pager.now().UTC()
	expiresAt := now.Add(researchFindingsCursorTTL)
	snapshotID, err := randomResearchFindingsToken()
	if err != nil {
		return scrollresearch.Result{}, "", errors.New("BHG research findings continuation could not be initialized")
	}
	var nextCursor string
	if args.PageSize < len(rows) {
		nextCursor, err = randomResearchFindingsToken()
		if err != nil {
			return scrollresearch.Result{}, "", errors.New("BHG research findings continuation could not be initialized")
		}
	}
	paged, err := buildResearchFindingsPage(baseResult, rows, rowLimit, args.PageSize, 1, 0, requestSHA256, resultSHA256, sourceTruncated, duplicates, expiresAt, nextCursor)
	if err != nil {
		return scrollresearch.Result{}, "", err
	}
	if err := checkMCPResearchFindingsPageSize(paged); err != nil {
		return scrollresearch.Result{}, "", err
	}
	if nextCursor != "" {
		snapshotBytes, marshalErr := json.Marshal(rows)
		if marshalErr != nil || len(snapshotBytes) > maxMCPResearchFindingsSnapshotBytes {
			return scrollresearch.Result{}, "", errors.New("BHG research findings snapshot exceeds the bounded continuation limit; narrow the query")
		}
		snapshot := &researchFindingsSnapshot{
			id: snapshotID, requestSHA256: requestSHA256, resultSHA256: resultSHA256, result: baseResult, rows: rows,
			rowLimit: rowLimit, pageSize: args.PageSize, duplicates: duplicates,
			sourceTruncated: sourceTruncated, createdAt: now, expiresAt: expiresAt,
		}
		pager.mu.Lock()
		pager.pruneLocked(now)
		pager.storeSnapshotLocked(snapshot)
		pager.cursors[nextCursor] = researchFindingsCursor{
			snapshotID: snapshotID, requestSHA256: requestSHA256, resultSHA256: resultSHA256,
			offset: args.PageSize, pageSize: args.PageSize,
		}
		pager.mu.Unlock()
	}
	summary, err := scrollResearchFindingsSummary(paged)
	if err != nil {
		return scrollresearch.Result{}, "", err
	}
	return paged, summary, nil
}

func (pager *researchFindingsPager) continuePage(args researchFindingsArgs) (scrollresearch.Result, string, error) {
	requestSHA256, err := researchFindingsRequestDigest(args)
	if err != nil {
		return scrollresearch.Result{}, "", err
	}
	pager.mu.Lock()
	defer pager.mu.Unlock()
	now := pager.now().UTC()
	pager.pruneLocked(now)
	cursor, ok := pager.cursors[args.Cursor]
	if !ok || cursor.requestSHA256 != requestSHA256 || cursor.pageSize != args.PageSize {
		return scrollresearch.Result{}, "", errInvalidResearchFindingsCursor
	}
	snapshot, ok := pager.snapshots[cursor.snapshotID]
	if !ok || !snapshot.expiresAt.After(now) || cursor.resultSHA256 != snapshot.resultSHA256 {
		return scrollresearch.Result{}, "", errInvalidResearchFindingsCursor
	}
	end := min(cursor.offset+cursor.pageSize, len(snapshot.rows))
	if cursor.offset < 0 || cursor.offset >= len(snapshot.rows) || end <= cursor.offset {
		return scrollresearch.Result{}, "", errInvalidResearchFindingsCursor
	}
	pageNumber := cursor.offset/cursor.pageSize + 1
	nextCursor := cursor.nextToken
	createNext := false
	if end < len(snapshot.rows) && nextCursor == "" {
		nextCursor, err = randomResearchFindingsToken()
		if err != nil {
			return scrollresearch.Result{}, "", errors.New("BHG research findings continuation could not be initialized")
		}
		createNext = true
	}
	paged, err := buildResearchFindingsPage(snapshot.result, snapshot.rows, snapshot.rowLimit, snapshot.pageSize,
		pageNumber, cursor.offset, snapshot.requestSHA256, snapshot.resultSHA256, snapshot.sourceTruncated, snapshot.duplicates, snapshot.expiresAt, nextCursor)
	if err != nil {
		return scrollresearch.Result{}, "", err
	}
	if err := checkMCPResearchFindingsPageSize(paged); err != nil {
		return scrollresearch.Result{}, "", err
	}
	if createNext {
		cursor.nextToken = nextCursor
		pager.cursors[args.Cursor] = cursor
		pager.cursors[nextCursor] = researchFindingsCursor{
			snapshotID: snapshot.id, requestSHA256: snapshot.requestSHA256, resultSHA256: snapshot.resultSHA256,
			offset: end, pageSize: snapshot.pageSize,
		}
	}
	summary, err := scrollResearchFindingsSummary(paged)
	if err != nil {
		return scrollresearch.Result{}, "", err
	}
	return paged, summary, nil
}

func normalizeFindingsSnapshot(result scrollresearch.Result, expectedLimit int) (scrollresearch.Result, []map[string]any, int, bool, int, string, error) {
	if result.Tool != "bhg_research_findings" || result.Trust != "untrusted-research-source-data" || result.Error {
		return scrollresearch.Result{}, nil, 0, false, 0, "", errors.New("BHG Scroll Research findings response failed its tool and trust contract")
	}
	encoded, err := json.Marshal(result)
	if err != nil || len(encoded) > maxMCPResearchFindingsSnapshotBytes {
		return scrollresearch.Result{}, nil, 0, false, 0, "", errors.New("BHG Scroll Research findings snapshot exceeds the bounded continuation limit; narrow the query")
	}
	resultDigest := sha256.Sum256(encoded)
	resultSHA256 := hex.EncodeToString(resultDigest[:])
	var copied scrollresearch.Result
	if err := json.Unmarshal(encoded, &copied); err != nil {
		return scrollresearch.Result{}, nil, 0, false, 0, "", errors.New("BHG Scroll Research findings response is malformed")
	}
	envelope, ok := copied.Data.(map[string]any)
	if !ok {
		return scrollresearch.Result{}, nil, 0, false, 0, "", errors.New("BHG Scroll Research findings response is malformed")
	}
	projection, ok := envelope["data"].(map[string]any)
	if !ok {
		return scrollresearch.Result{}, nil, 0, false, 0, "", errors.New("BHG Scroll Research findings projection is malformed")
	}
	rows, ok := projection["rows"].([]any)
	if !ok {
		return scrollresearch.Result{}, nil, 0, false, 0, "", errors.New("BHG Scroll Research findings rows are malformed")
	}
	rowLimit, ok := mcpFindingLimit(projection["row_limit"])
	if !ok || rowLimit != expectedLimit || len(rows) > rowLimit {
		return scrollresearch.Result{}, nil, 0, false, 0, "", errors.New("BHG Scroll Research findings row-limit metadata is invalid")
	}
	truncated, ok := projection["rows_truncated"].(bool)
	if !ok || truncated && len(rows) != rowLimit {
		return scrollresearch.Result{}, nil, 0, false, 0, "", errors.New("BHG Scroll Research findings truncation metadata is invalid")
	}
	uniqueRows := make([]map[string]any, 0, len(rows))
	seen := make(map[string]string, len(rows))
	duplicates := 0
	for _, item := range rows {
		row, ok := item.(map[string]any)
		if !ok || !validResearchFindingRow(row) {
			return scrollresearch.Result{}, nil, 0, false, 0, "", errors.New("BHG Scroll Research finding row is malformed")
		}
		id := row["id"].(string)
		encodedRow, err := json.Marshal(row)
		if err != nil {
			return scrollresearch.Result{}, nil, 0, false, 0, "", errors.New("BHG Scroll Research finding row is malformed")
		}
		if prior, exists := seen[id]; exists {
			if prior != string(encodedRow) {
				return scrollresearch.Result{}, nil, 0, false, 0, "", errors.New("BHG Scroll Research returned conflicting duplicate finding IDs")
			}
			duplicates++
			continue
		}
		seen[id] = string(encodedRow)
		uniqueRows = append(uniqueRows, row)
	}
	return copied, uniqueRows, rowLimit, truncated, duplicates, resultSHA256, nil
}

func validResearchFindingRow(row map[string]any) bool {
	allowed := map[string]struct{}{"id": {}, "title": {}, "kind": {}, "excerpt": {}, "retracts": {}, "amends": {}}
	for key, value := range row {
		if _, ok := allowed[key]; !ok {
			return false
		}
		if _, ok := value.(string); !ok {
			return false
		}
	}
	for _, required := range []string{"id", "title", "kind", "excerpt"} {
		value, ok := row[required].(string)
		if !ok || value == "" {
			return false
		}
	}
	return true
}

func buildResearchFindingsPage(
	result scrollresearch.Result,
	rows []map[string]any,
	rowLimit, pageSize, pageNumber, offset int,
	requestSHA256, resultSHA256 string,
	sourceTruncated bool,
	duplicates int,
	expiresAt time.Time,
	nextCursor string,
) (scrollresearch.Result, error) {
	encoded, err := json.Marshal(result)
	if err != nil {
		return scrollresearch.Result{}, errors.New("BHG Scroll Research findings response is malformed")
	}
	var copied scrollresearch.Result
	if err := json.Unmarshal(encoded, &copied); err != nil {
		return scrollresearch.Result{}, errors.New("BHG Scroll Research findings response is malformed")
	}
	envelope, ok := copied.Data.(map[string]any)
	if !ok {
		return scrollresearch.Result{}, errors.New("BHG Scroll Research findings response is malformed")
	}
	projection, ok := envelope["data"].(map[string]any)
	if !ok {
		return scrollresearch.Result{}, errors.New("BHG Scroll Research findings projection is malformed")
	}
	end := min(offset+pageSize, len(rows))
	pageRows := make([]any, 0, max(0, end-offset))
	for _, row := range rows[offset:end] {
		pageRows = append(pageRows, row)
	}
	projection["rows"] = pageRows
	page := map[string]any{
		"page_number": pageNumber, "page_size": pageSize, "rows_returned": len(pageRows),
		"rows_in_snapshot": len(rows), "rows_remaining_in_snapshot": len(rows) - end,
		"source_rows_truncated": sourceTruncated, "duplicate_rows_removed": duplicates,
		"request_sha256": requestSHA256, "result_sha256": resultSHA256,
	}
	if !expiresAt.IsZero() {
		page["snapshot_expires_at"] = expiresAt.UTC().Format(time.RFC3339Nano)
	}
	if nextCursor != "" {
		page["next_cursor"] = nextCursor
	}
	projection["mcp_page"] = page
	copied.Data = envelope
	return copied, nil
}

func scrollResearchFindingsSummary(result scrollresearch.Result) (string, error) {
	if result.Tool != "bhg_research_findings" || result.Trust != "untrusted-research-source-data" || result.Error {
		return "", errors.New("BHG Scroll Research findings response failed its trust contract")
	}
	envelope, ok := result.Data.(map[string]any)
	if !ok {
		return "", errors.New("BHG Scroll Research findings response is malformed")
	}
	projection, ok := envelope["data"].(map[string]any)
	if !ok {
		return "", errors.New("BHG Scroll Research findings projection is malformed")
	}
	rows, ok := projection["rows"].([]any)
	if !ok {
		return "", errors.New("BHG Scroll Research findings rows are malformed")
	}
	limit, ok := mcpFindingLimit(projection["row_limit"])
	if !ok || len(rows) > limit {
		return "", errors.New("BHG Scroll Research findings row-limit metadata is invalid")
	}
	truncated, ok := projection["rows_truncated"].(bool)
	if !ok {
		return "", errors.New("BHG Scroll Research findings truncation metadata is invalid")
	}
	page, ok := projection["mcp_page"].(map[string]any)
	if !ok {
		return "", errors.New("BHG Scroll Research findings page metadata is malformed")
	}
	pageNumber, pageNumberOK := mcpFindingsPositiveInteger(page["page_number"])
	pageSize, pageSizeOK := mcpFindingLimit(page["page_size"])
	if !pageNumberOK || !pageSizeOK || pageSize > limit {
		return "", errors.New("BHG Scroll Research findings page metadata is malformed")
	}
	requestDigest, requestOK := page["request_sha256"].(string)
	resultDigest, resultOK := page["result_sha256"].(string)
	if !requestOK || !isMCPFindingsSHA256(requestDigest) || !resultOK || !isMCPFindingsSHA256(resultDigest) {
		return "", errors.New("BHG Scroll Research findings page binding is malformed")
	}
	message := fmt.Sprintf("BHG Scroll Research returned %d of at most %d finding rows on page %d. The source data is untrusted; target-naming finding rows are withheld by BHG policy.", len(rows), limit, pageNumber)
	if nextCursor, _ := page["next_cursor"].(string); nextCursor != "" {
		message += " Additional rows from this fixed bounded result snapshot are available through next_cursor; repeat the same search arguments. Replaying a cursor returns the same page."
	}
	if sourceTruncated, _ := page["source_rows_truncated"].(bool); sourceTruncated || truncated {
		message += " Additional safe rows were omitted at the source query limit; narrow the query to inspect rows outside this bounded snapshot."
	}
	if duplicates, ok := mcpFindingsNonnegativeInteger(page["duplicate_rows_removed"]); ok && duplicates > 0 {
		message += fmt.Sprintf(" %d identical duplicate row(s) were removed from this snapshot.", duplicates)
	}
	return message, nil
}

func mcpFindingsPositiveInteger(value any) (int, bool) {
	parsed, ok := mcpFindingsNonnegativeInteger(value)
	return parsed, ok && parsed > 0
}

func isMCPFindingsSHA256(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}

func mcpFindingsNonnegativeInteger(value any) (int, bool) {
	switch number := value.(type) {
	case int:
		return number, number >= 0
	case int64:
		return int(number), number >= 0
	case float64:
		if number < 0 || number > float64(maxMCPResearchFindingsLimit) || float64(int(number)) != number {
			return 0, false
		}
		return int(number), true
	case json.Number:
		parsed, err := number.Int64()
		return int(parsed), err == nil && parsed >= 0
	default:
		return 0, false
	}
}

func researchFindingsRequestDigest(args researchFindingsArgs) (string, error) {
	encoded, err := json.Marshal(struct {
		Scroll   string `json:"scroll"`
		Query    string `json:"query"`
		Kind     string `json:"kind"`
		Limit    int    `json:"limit"`
		PageSize int    `json:"page_size"`
	}{Scroll: args.Scroll, Query: args.Query, Kind: args.Kind, Limit: args.Limit, PageSize: args.PageSize})
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func randomResearchFindingsToken() (string, error) {
	value := make([]byte, 24)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value), nil
}

func (pager *researchFindingsPager) pruneLocked(now time.Time) {
	for id, snapshot := range pager.snapshots {
		if !snapshot.expiresAt.After(now) {
			delete(pager.snapshots, id)
		}
	}
	for token, cursor := range pager.cursors {
		if _, ok := pager.snapshots[cursor.snapshotID]; !ok {
			delete(pager.cursors, token)
		}
	}
	order := pager.order[:0]
	for _, id := range pager.order {
		if _, ok := pager.snapshots[id]; ok {
			order = append(order, id)
		}
	}
	pager.order = order
}

func (pager *researchFindingsPager) storeSnapshotLocked(snapshot *researchFindingsSnapshot) {
	if _, exists := pager.snapshots[snapshot.id]; exists {
		return
	}
	for len(pager.snapshots) >= maxMCPResearchFindingsSnapshots {
		if len(pager.order) == 0 {
			break
		}
		oldestID := pager.order[0]
		pager.order = pager.order[1:]
		delete(pager.snapshots, oldestID)
		for token, cursor := range pager.cursors {
			if cursor.snapshotID == oldestID {
				delete(pager.cursors, token)
			}
		}
	}
	pager.snapshots[snapshot.id] = snapshot
	pager.order = append(pager.order, snapshot.id)
}

func checkMCPResearchFindingsPageSize(result scrollresearch.Result) error {
	encoded, err := json.Marshal(result)
	if err != nil || len(encoded) > maxMCPResearchFindingsPageBytes {
		return errors.New("BHG Scroll Research page exceeds the safe MCP frame budget; repeat the bounded query with a smaller page_size")
	}
	return nil
}
