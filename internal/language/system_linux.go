package language

import "os"

// system gives the language of the system, e.g. "pl".
func system() string {
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if value := os.Getenv(name); value != "" {
			return value[:min(2, len(value))]
		}
	}
	return ""
}
