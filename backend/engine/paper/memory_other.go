//go:build !linux

package paper

// limitMemory does nothing: only Linux limits a program that already runs. The size of each
// part holds the memory too.
func limitMemory(int, uint64) error { return nil }
