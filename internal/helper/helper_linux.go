package helper

import "errors"

// Na Linuksie czujniki podaje jądro, więc nie ma czego instalować.

var errLinux = errors.New("na Linuksie sterownik nie jest potrzebny")

func current(string) State  { return State{Service: Missing} }
func driverVersion() string { return "" }
func InstallDriver() error  { return errLinux }
func lastFailure() string   { return "" }
func Command(string) error  { return errLinux }
func Known(string) bool     { return false }
func Serve(string) error    { return errLinux }
func DriverReady() bool     { return true }
