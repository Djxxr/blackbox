// Package drivers goes back to the previous driver of a device, the same way as “Roll Back Driver” in Device Manager.
// Windows keeps that previous driver itself. Blackbox downloads nothing and chooses no files.
package drivers

import (
	"encoding/base64"
	"errors"
	"strings"
)

const Command = "driver-back"

// Device is a device whose driver can be changed without a chance that the computer won't start.
type Device struct {
	Name    string `json:"name"`
	Class   string `json:"class"`
	Version string `json:"version"`
}

// Result is what the administrator process reports.
type Result struct {
	Device  string `json:"device"`
	Before  string `json:"before"`
	After   string `json:"after"`
	Restart bool   `json:"restart"`
	Failure string `json:"failure"`
}

// classes is the kinds of devices that may be touched. Disks and the board are left out on purpose, because without them the system won't start.
var classes = map[string]bool{"Display": true, "Net": true, "MEDIA": true, "Bluetooth": true}

var (
	ErrNoPrevious = errors.New("Windows doesn't keep a previous driver for this device, so there is nothing to go back to. You can install an older one from the manufacturer's site")
	errMissing    = errors.New("this device isn't connected any more")
)

// Pack turns the name of a device into one word for the command line.
func Pack(name string) string { return base64.RawURLEncoding.EncodeToString([]byte(name)) }

func Unpack(word string) (string, error) {
	name, err := base64.RawURLEncoding.DecodeString(word)
	return string(name), err
}

// Match finds the device a change was about: by its whole name, or by the manufacturer and kind as Windows Update writes them.
func Match(devices []Device, change string) (Device, bool) {
	change = strings.ToLower(change)
	for _, device := range devices {
		if len(device.Name) > 3 && strings.Contains(change, strings.ToLower(device.Name)) {
			return device, true
		}
	}
	var found []Device
	for _, device := range devices {
		maker, _, _ := strings.Cut(strings.ToLower(device.Name), " ")
		maker, _, _ = strings.Cut(maker, "(")
		if len(maker) >= 3 && strings.Contains(change, maker) && strings.Contains(change, "- "+strings.ToLower(device.Class)+" -") {
			found = append(found, device)
		}
	}
	if len(found) != 1 { // two cards from one manufacturer can't be told apart, and guessing would change the wrong one
		return Device{}, false
	}
	return found[0], true
}
