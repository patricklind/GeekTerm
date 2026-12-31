//go:build !windows

package connection

func ofTheSystem(string) bool { return true }
