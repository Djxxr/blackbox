package helper

import "errors"

// On Linux the kernel gives the sensors, so there is nothing to install.

var errLinux = errors.New("the driver isn't needed on Linux")

func current(string) State  { return State{Service: Missing} }
func driverVersion() string { return "" }
func InstallDriver() error  { return errLinux }
func lastFailure() string   { return "" }
func Command(string) error  { return errLinux }
func Known(string) bool     { return false }
func Serve(string) error    { return errLinux }
func DriverReady() bool     { return true }
