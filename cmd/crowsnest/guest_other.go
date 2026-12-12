//go:build !darwin || !arm64 || guest

package main

// Linux hosts use their own executable inside the VM.
func extractGuest(string) (string, error) { return "", nil }
