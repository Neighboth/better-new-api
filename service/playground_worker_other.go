//go:build !linux

package service

import (
	"errors"
	"time"
)

func configureSandboxWorkerLimits(_ int, _ time.Duration) error {
	return errors.New("secure sandbox workers require Linux namespaces")
}

func createSandboxHTTPBrokerPipes() (string, error) {
	return "", errors.New("secure sandbox workers require Linux namespaces")
}
