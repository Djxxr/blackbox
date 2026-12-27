package boots

import (
	"fmt"
	"strings"
	"time"

	"blackbox/internal/deep"
	"blackbox/internal/run"
)

const startQuery = `Provider[@Name='Microsoft-Windows-Kernel-Boot'] and EventID=27
	or Provider[@Name='Microsoft-Windows-Kernel-General'] and EventID=12
	or Provider[@Name='Microsoft-Windows-Winlogon'] and EventID=7001`

// Starts gives starts and sign-ins since the given moment. A standard account may read them.
func Starts(from time.Time) ([]Start, error) {
	filter := fmt.Sprintf("*[System[(%s) and TimeCreated[timediff(@SystemTime) <= %d]]]", strings.Join(strings.Fields(startQuery), " "), time.Since(from).Milliseconds()+1000)
	output, err := run.Output("wevtutil.exe", "qe", "System", "/q:"+filter, "/f:xml", "/rd:true", "/c:2000", "/uni:true")
	return parseStarts(output), err
}

// Now has nothing to give on Windows, because only the administrator can read how long the whole start took.
func Now(Start) (deep.BootRun, bool) { return deep.BootRun{}, false }
