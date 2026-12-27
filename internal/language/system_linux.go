package language

import (
	"os"
	"strings"
)

func systemPolish() bool {
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if value := os.Getenv(name); value != "" {
			return strings.HasPrefix(value, "pl")
		}
	}
	return false
}
