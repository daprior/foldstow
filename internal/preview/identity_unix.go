//go:build unix

package preview

import (
	"fmt"
	"io/fs"
	"syscall"
)

// fileIdentity returns "dev:inode" when the OS exposes them, so the cache
// key tracks the file itself rather than only its path.
func fileIdentity(info fs.FileInfo) string {
	if st, ok := info.Sys().(*syscall.Stat_t); ok && st != nil {
		return fmt.Sprintf("%d:%d", st.Dev, st.Ino)
	}
	return ""
}
