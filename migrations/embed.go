package migrations

import "embed"

// FS embeds all SQL migration files so migrations can run standalone via cmd/migrate or at startup.
//
//go:embed *.sql
var FS embed.FS
