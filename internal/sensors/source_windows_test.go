package sensors

import (
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestReadingNeverFails(t *testing.T) {
	reader := New()
	for range 2 {
		readings, source := reader.Read(true)
		t.Logf("%v %+v", source, readings)
	}
	t.Log(listBatteries())
}

// Pamięć współdzielona pod tą samą nazwą, którą tworzy HWiNFO.
func TestHwinfoSharedMemory(t *testing.T) {
	sample := hwinfoSample(time.Now())
	name, _ := syscall.UTF16PtrFromString(`Global\HWiNFO_SENS_SM2`)
	mapping, err := syscall.CreateFileMapping(syscall.InvalidHandle, nil, syscall.PAGE_READWRITE, 0, uint32(len(sample)), name)
	if mapping == 0 {
		t.Skip("system nie pozwolił utworzyć pamięci współdzielonej:", err)
	}
	defer syscall.CloseHandle(mapping)
	address, err := syscall.MapViewOfFile(mapping, syscall.FILE_MAP_WRITE, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.UnmapViewOfFile(address)
	view := *(*unsafe.Pointer)(unsafe.Pointer(&address))
	copy(unsafe.Slice((*byte)(view), len(sample)), sample)
	reader := New()
	readings, source := reader.Read(true)
	if rail, ok := find(readings, "+12V"); source != HWiNFO || !ok || rail.Value != 11.9 {
		t.Fatalf("%v %+v", source, readings)
	}
}
