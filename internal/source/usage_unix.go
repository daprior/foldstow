//go:build unix

package source

import "golang.org/x/sys/unix"

// Usage returns total/used/free bytes of the filesystem holding the source
// root. On error all values are zero.
func (s *Source) Usage() Usage {
	var st unix.Statfs_t
	if err := unix.Statfs(s.Root, &st); err != nil {
		return Usage{}
	}
	bsize := uint64(st.Bsize)
	total := st.Blocks * bsize
	free := st.Bavail * bsize
	used := (st.Blocks - st.Bfree) * bsize
	return Usage{Total: total, Used: used, Free: free}
}
