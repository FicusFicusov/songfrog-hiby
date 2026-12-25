//go:build !linux && !darwin

package main

// Only the HiBy installs its own updates. The desktop USB app never writes
// firmware or app files. Checks on each write remain active in portable tests.
func checkUpdateSpace(dir string, bytes int64, files int) error { return nil }
