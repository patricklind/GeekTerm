//go:build !windows && !darwin

package nettools

func largest() int { return 65000 }
