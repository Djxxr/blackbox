package sensors

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"time"

	"blackbox/internal/disks"
)

// The Blackbox Sensors service reads the hardware as administrator and publishes only numbers in shared memory.
// The rest of the program runs on a standard account and can only read that memory.
//
// Layout: marker, version, change counter, length, time and JSON content. An odd counter means that a write is in progress.
const (
	SharedName = `Global\BlackboxSensors`
	SharedSize = 64 << 10
	Protocol   = 1 // grows when the layout or the meaning of the data changes

	sharedMark   = "BBXS"
	sharedHeader = 32
	sharedStale  = 30 * time.Second
	sharedTries  = 5
)

// Shared is the content the service publishes.
type Shared struct {
	Readings []Reading      `json:"readings"`
	Chip     string         `json:"chip"`
	Board    string         `json:"board"`
	Problem  string         `json:"problem"` // why there are no readings, in an ordinary sentence
	Disks    []disks.Health `json:"disks,omitempty"`
	Version  string         `json:"version"` // the version of Blackbox the service comes from
}

// Encode writes the content into the given memory.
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

// decodeShared reads a copy of the memory. False means that there is no data, it is old or it is changing right now.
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

// ReadShared returns what the service published last.
func ReadShared() (Shared, bool) {
	for range sharedTries {
		first := readMapping(SharedName, SharedSize)
		if len(first) < sharedHeader {
			return Shared{}, false
		}
		second := readMapping(SharedName, sharedHeader)
		if len(second) < sharedHeader || string(first[8:12]) != string(second[8:12]) {
			continue // a write hit the middle of reading
		}
		if shared, ok := decodeShared(first, time.Now()); ok {
			return shared, true
		}
		time.Sleep(time.Millisecond)
	}
	return Shared{}, false
}
