package migrations

import "embed"

// Files 保存按版本顺序执行的内嵌 SQL 迁移。
//
//go:embed *.sql
var Files embed.FS
