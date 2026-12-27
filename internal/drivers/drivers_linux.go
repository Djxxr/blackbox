package drivers

import "errors"

// On Linux drivers come with the kernel and packages, so there is nothing to roll back one by one.

func Present() []Device { return nil }

func Rollback(name string) Result {
	return Result{Device: name, Failure: errors.New("on Linux drivers come with the kernel").Error()}
}
