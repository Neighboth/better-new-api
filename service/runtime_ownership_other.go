//go:build !linux

package service

// PrepareRuntimeDataOwnership has no effect outside Linux containers.
func PrepareRuntimeDataOwnership() error { return nil }
