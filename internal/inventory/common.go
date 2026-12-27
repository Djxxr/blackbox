package inventory

import (
	"crypto/sha256"
	"fmt"
	"os"
	"slices"
	"strings"
)

// firstTemporaryPort is the start of the range from which the system draws ports for a moment.
const firstTemporaryPort = 32768

// chatter is the ports on which programs only look around the home network (mDNS, SSDP and the like).
var chatter = []uint16{137, 138, 1900, 5353, 5355}

// worthNoting filters out ports that come and go in the ordinary work of programs.
func worthNoting(protocol string, port uint16, local bool) bool {
	if port >= firstTemporaryPort && (local || protocol == "UDP") {
		return false
	}
	return protocol != "UDP" || !slices.Contains(chatter, port)
}

// portItem describes a program waiting for connections. Ports drawn at every start
// merge into one entry per program, because otherwise every restart would look like a change.
func portItem(protocol string, port uint16, program string, local bool) Item {
	reach := "from the network"
	if local {
		reach = "this computer only"
	}
	number, value := fmt.Sprint(port), program
	if port >= firstTemporaryPort {
		number = "temporary"
	}
	key := fmt.Sprintf("%s:%s:%s:%t", protocol, number, program, local)
	name := fmt.Sprintf("%s %s", protocol, number)
	if program != "" {
		name += ", " + program
	}
	return Item{Key: key, Name: name, Value: value, Note: reach}
}

// hosts lists addresses replaced on this computer. Such an entry can keep a website from opening.
func hosts(path string) []Item {
	content, _ := os.ReadFile(path)
	var items []Item
	for line := range strings.Lines(string(content)) {
		line, _, _ = strings.Cut(line, "#")
		if line = strings.Join(strings.Fields(line), " "); line != "" {
			items = append(items, Item{Key: "hosts:" + line, Name: line, Note: "hosts file"})
		}
	}
	return items
}

func fingerprint(content []byte) string {
	return fmt.Sprintf("content %x", sha256.Sum256(content))[:len("content ")+8]
}
