package shell

import "os"

func Harden() {}

func CleanEnvironment() {
	os.Clearenv()
	os.Setenv("PATH", "/usr/sbin:/usr/bin:/sbin:/bin")
	os.Setenv("LC_ALL", "C.UTF-8")
}
