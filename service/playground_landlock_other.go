//go:build !linux

package service

func detectLandlockABI() int { return 0 }

func probeLandlockSandbox() bool            { return false }
func RunPlaygroundLandlockProbe() bool      { return false }

func applyWorkerLandlockSandbox(string, string, int) error {
	return errSandboxLandlockUnsupported
}

func sandboxProxyPort(string) int { return 0 }

func landlockWorkerEnvironment(string, string, string) []string { return nil }
