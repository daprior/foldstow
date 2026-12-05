//go:build !unix

package source

// Usage is not implemented on this platform and returns zeros.
func (s *Source) Usage() Usage { return Usage{} }
