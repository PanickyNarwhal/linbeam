//go:build !linux

package filedialog

import "context"

type noopBackend struct{}

func newPlatformBackend() Backend {
	return noopBackend{}
}

func (noopBackend) RunDialog(_ context.Context, _ DialogRequest) DialogResponse {
	return DialogResponse{Status: "fallback"}
}

func (noopBackend) RevealPath(_ context.Context, _ string, _ bool) bool {
	return false
}
