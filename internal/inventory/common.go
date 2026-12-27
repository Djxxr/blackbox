package inventory

import (
	"crypto/sha256"
	"fmt"
	"os"
	"slices"
	"strings"
)

// firstTemporaryPort to początek zakresu, z którego system losuje porty na chwilę.
const firstTemporaryPort = 32768

// chatter to porty, na których programy tylko rozglądają się po sieci domowej (mDNS, SSDP i podobne).
var chatter = []uint16{137, 138, 1900, 5353, 5355}

// worthNoting odsiewa porty, które pojawiają się i znikają przy zwykłej pracy programów.
func worthNoting(protocol string, port uint16, local bool) bool {
	if port >= firstTemporaryPort && (local || protocol == "UDP") {
		return false
	}
	return protocol != "UDP" || !slices.Contains(chatter, port)
}

// portItem opisuje program, który czeka na połączenia. Porty losowane przy każdym starcie
// zlewają się w jeden wpis na program, bo inaczej każdy restart wyglądałby jak zmiana.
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

// hosts wypisuje adresy podmienione na tym komputerze. Przez taki wpis strona potrafi się nie otwierać.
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
