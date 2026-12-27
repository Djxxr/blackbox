package sensors

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"time"

	"blackbox/internal/disks"
)

// Usługa Blackbox Sensors czyta sprzęt jako administrator i wystawia same liczby w pamięci współdzielonej.
// Reszta programu działa na zwykłym koncie i może tę pamięć tylko czytać.
//
// Układ: znacznik, wersja, licznik zmian, długość, czas i treść JSON. Nieparzysty licznik znaczy, że trwa zapis.
const (
	SharedName = `Global\BlackboxSensors`
	SharedSize = 64 << 10
	Protocol   = 1 // rośnie, gdy zmienia się układ albo znaczenie danych

	sharedMark   = "BBXS"
	sharedHeader = 32
	sharedStale  = 30 * time.Second
	sharedTries  = 5
)

// Shared to treść, którą wystawia usługa.
type Shared struct {
	Readings []Reading      `json:"readings"`
	Chip     string         `json:"chip"`
	Board    string         `json:"board"`
	Problem  string         `json:"problem"` // czemu nie ma odczytów, zwykłym zdaniem
	Disks    []disks.Health `json:"disks,omitempty"`
	Version  string         `json:"version"` // wersja Blackboxa, z której pochodzi usługa
}

// Encode zapisuje treść w podanej pamięci.
func (s Shared) Encode(memory []byte, now time.Time) error {
	content, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if sharedHeader+len(content) > len(memory) {
		return errors.New("too many readings")
	}
	order := binary.LittleEndian
	turn := order.Uint32(memory[8:]) | 1
	order.PutUint32(memory[8:], turn)
	copy(memory, sharedMark)
	order.PutUint32(memory[4:], Protocol)
	order.PutUint32(memory[12:], uint32(len(content)))
	order.PutUint64(memory[16:], uint64(now.UnixMilli()))
	copy(memory[sharedHeader:], content)
	order.PutUint32(memory[8:], turn+1)
	return nil
}

// decodeShared czyta kopię pamięci. Fałsz znaczy, że danych nie ma, są stare albo właśnie się zmieniają.
func decodeShared(memory []byte, now time.Time) (Shared, bool) {
	var shared Shared
	if len(memory) < sharedHeader || string(memory[:4]) != sharedMark {
		return shared, false
	}
	order := binary.LittleEndian
	length := int(order.Uint32(memory[12:]))
	at := time.UnixMilli(int64(order.Uint64(memory[16:])))
	if order.Uint32(memory[4:]) != Protocol || order.Uint32(memory[8:])&1 != 0 || length > len(memory)-sharedHeader || now.Sub(at).Abs() > sharedStale {
		return shared, false
	}
	return shared, json.Unmarshal(memory[sharedHeader:sharedHeader+length], &shared) == nil
}

// ReadShared zwraca to, co ostatnio wystawiła usługa.
func ReadShared() (Shared, bool) {
	for range sharedTries {
		first := readMapping(SharedName, SharedSize)
		if len(first) < sharedHeader {
			return Shared{}, false
		}
		second := readMapping(SharedName, sharedHeader)
		if len(second) < sharedHeader || string(first[8:12]) != string(second[8:12]) {
			continue // zapis trafił w środek czytania
		}
		if shared, ok := decodeShared(first, time.Now()); ok {
			return shared, true
		}
		time.Sleep(time.Millisecond)
	}
	return Shared{}, false
}
