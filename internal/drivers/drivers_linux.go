package drivers

import "errors"

func Present() []Device { return nil }

func Rollback(name string) Result {
	return Result{Device: name, Failure: errors.New("on Linux drivers come with the kernel").Error()}
}
