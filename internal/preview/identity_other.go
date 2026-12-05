//go:build !unix

package preview

import "io/fs"

func fileIdentity(info fs.FileInfo) string { return "" }
