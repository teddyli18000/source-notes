//go:build !windows && !linux && !darwin

package platform

import "fmt"

// AcquireSingleInstance is not implemented on these platforms; starting twice is
// allowed, so there is never a copy to describe.
func AcquireSingleInstance(_ string, _ bool) (bool, InstanceInfo) { return true, InstanceInfo{} }

// WaitForSettingsRequest has nothing to listen to here.
func WaitForSettingsRequest(_ func()) {}

// stopCommand and cannotNameHolder belong to the message InstanceInfo.Note builds
// on every platform, so they are here as well even though no copy of the program
// is turned away on these systems.
func stopCommand(pid int) string { return fmt.Sprintf("kill %d", pid) }

func cannotNameHolder() string {
	return "this platform cannot name the process that holds the single instance"
}
