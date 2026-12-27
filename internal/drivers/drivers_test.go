package drivers

import "testing"

func TestMatchDoesNotGuess(t *testing.T) {
	devices := []Device{{"NVIDIA GeForce RTX 3060", "Display", "32.0.15.9144"}, {"Realtek PCIe GbE Family Controller", "Net", "1"}, {"Realtek High Definition Audio", "MEDIA", "2"}, {"Intel(R) Wi-Fi 6 AX200 160MHz", "Net", "3"}}
	for change, want := range map[string]string{
		"Drivers, change: NVIDIA GeForce RTX 3060: 32.0.15.9144": "NVIDIA GeForce RTX 3060",
		"Update: NVIDIA - Display - 32.0.15.9144":                "NVIDIA GeForce RTX 3060",
		"Update: Realtek - MEDIA - 6.0.1":                        "Realtek High Definition Audio",
		"Update: Intel - Net - 23.60":                            "Intel(R) Wi-Fi 6 AX200 160MHz",
		"Update: NVIDIA - System - 1.0":                          "",
		"Update: 2026-12 Cumulative Update (KB5072033)":          "",
	} {
		if got, _ := Match(devices, change); got.Name != want {
			t.Errorf("%s: %q", change, got.Name)
		}
	}
	if _, ok := Match(append(devices, Device{"NVIDIA GeForce GT 710", "Display", "4"}), "Update: NVIDIA - Display - 32.0"); ok {
		t.Error("with two cards it guessed one")
	}
	if name, err := Unpack(Pack(devices[3].Name)); err != nil || name != devices[3].Name {
		t.Error(name, err)
	}
}

func TestUnknownDeviceIsRefused(t *testing.T) {
	t.Log(Present())
	if result := Rollback("No Such Device 9000"); result.Failure == "" || result.Before != "" {
		t.Errorf("%+v", result)
	}
}
