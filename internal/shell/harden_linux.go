package shell

import "os"

func Harden() {}

// CleanEnvironment zostawia tylko stałą ścieżkę do programów systemu. pkexec robi to samo, ale nie warto na nim polegać.
func CleanEnvironment() {
	os.Clearenv()
	os.Setenv("PATH", "/usr/sbin:/usr/bin:/sbin:/bin")
	os.Setenv("LC_ALL", "C.UTF-8")
}
