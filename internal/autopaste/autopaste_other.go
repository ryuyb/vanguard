//go:build !darwin && !windows

package autopaste

// New returns an unsupported Paster on platforms without native auto-paste
// support (Quick Access gracefully falls back to Copy).
func New() Paster {
	return unsupportedPaster{}
}
