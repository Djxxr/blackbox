package shell

import "os"

func Harden() {}

// CleanEnvironment leaves only a fixed path to the system's programs. pkexec does the same, but it isn't worth relying on.
func CleanEnvironment() {
	os.Clearenv()
	os.Setenv("PATH", "/usr/sbin:/usr/bin:/sbin:/bin")
	os.Setenv("LC_ALL", "C.UTF-8")
}
