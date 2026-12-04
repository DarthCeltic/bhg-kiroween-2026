package migrations

import "embed"

// Files contains the ordered SQLite schema migrations shipped with BHG.
// Migration files are immutable after release; later changes use a new version.
//
//go:embed *.sql
var Files embed.FS
