package helper

import (
	"errors"
	"fmt"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"blackbox/internal/disks"
	"blackbox/internal/pawn"
	"blackbox/internal/probe"
	"blackbox/internal/sensors"
	"blackbox/internal/service"
	"blackbox/internal/winreg"
)

const (
	readEvery  = 5 * time.Second
	guardTime  = time.Minute // tyle spokojnej pracy wystarczy, żeby uznać, że odczyt nie wiesza komputera
	openAgain  = time.Minute
	disksEvery = 6 * time.Hour
	firstDelay = 2 * time.Second

	pageReadWrite = 4
	mapWrite      = 2
	// System i administrator mogą wszystko, a zalogowani użytkownicy mogą tylko czytać.
	readable = "D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GR;;;AU)"

	biosKey      = `HARDWARE\DESCRIPTION\System\BIOS`
	processorKey = `HARDWARE\DESCRIPTION\System\CentralProcessor\0`
)

var (
	kernel32      = syscall.NewLazyDLL("kernel32.dll")
	createMapping = kernel32.NewProc("CreateFileMappingW")
)

// Serve działa jako usługa Windowsa aż do jej zatrzymania.
func Serve(version string) error {
	return service.Serve(definition, service.Events{}, func(stop <-chan struct{}) error { return publish(version, stop) },
		func(err error) { definition.Remember(failureValue, err.Error()) })
}

// publish czyta czujniki i wystawia je w pamięci współdzielonej, aż `stop` zostanie zamknięty.
func publish(version string, stop <-chan struct{}) error {
	memory, closeMemory, err := openMemory()
	if err != nil {
		return err
	}
	defer closeMemory()
	identity := Identify()
	shared := sensors.Shared{Version: version, Board: strings.TrimSpace(identity.Maker + " " + identity.Board)}
	show := func(problem string, readings []sensors.Reading) {
		shared.Problem, shared.Readings = problem, readings
		if err := shared.Encode(memory, time.Now()); err != nil {
			shared.Readings = nil
			shared.Problem = err.Error()
			shared.Encode(memory, time.Now())
		}
	}
	pause := func(length time.Duration) bool {
		select {
		case <-stop:
			return false
		case <-time.After(length):
			return true
		}
	}

	// Jeśli poprzednim razem komputer stanął w pierwszej minucie czytania, usługa nie próbuje sama jeszcze raz.
	// Bez tego zły odczyt mógłby wywracać komputer przy każdym starcie.
	if definition.Remembered(guardValue) != "" {
		for ok := true; ok; ok = pause(readEvery) {
			show("poprzednim razem komputer wyłączył się tuż po starcie odczytu, więc usługa czeka na Twoją decyzję", nil)
		}
		return nil
	}
	show("", nil)
	if !pause(firstDelay) {
		return nil
	}

	// Dyski nie potrzebują sterownika PawnIO, więc idą własnym, dużo wolniejszym rytmem.
	var disksRead time.Time
	readDisks := func(now time.Time) {
		if disksRead.IsZero() || now.Sub(disksRead) > disksEvery {
			disksRead = now
			shared.Disks, _ = disks.ReadAsAdmin()
		}
	}
	var driver *pawn.Driver
	var reader *probe.Probe
	var opened, began time.Time
	guarded := false
	defer func() {
		if driver != nil {
			driver.Close()
		}
		if guarded {
			definition.Forget(guardValue)
		}
	}()
	for ok := true; ok; ok = pause(readEvery) {
		now := time.Now()
		readDisks(now)
		if driver == nil {
			if now.Sub(opened) < openAgain {
				show(shared.Problem, nil)
				continue
			}
			opened = now
			if driver, err = pawn.Open(identity.Vendor); err != nil {
				driver = nil
				show(explain(err), nil)
				continue
			}
			reader, began, guarded = probe.New(driver, identity), now, true
			definition.Remember(guardValue, now.Format(time.RFC3339))
		}
		readings := reader.Read(now)
		shared.Chip = reader.Chip()
		problem := ""
		if len(readings) == 0 {
			problem = "sterownik działa, ale ten procesor i płyta nie są jeszcze obsługiwane"
		}
		show(problem, readings)
		if guarded && time.Since(began) > guardTime {
			guarded = false
			definition.Forget(guardValue)
		}
	}
	return nil
}

func explain(err error) string {
	switch {
	case errors.Is(err, syscall.ERROR_FILE_NOT_FOUND), errors.Is(err, syscall.ERROR_PATH_NOT_FOUND):
		return "sterownik PawnIO nie działa. Zainstaluj go albo uruchom komputer ponownie"
	case errors.Is(err, syscall.ERROR_ACCESS_DENIED):
		return "Windows nie pozwolił użyć sterownika PawnIO"
	}
	return err.Error()
}

func openMemory() ([]byte, func(), error) {
	attributes, free, err := pawn.Security(readable)
	if err != nil {
		return nil, nil, err
	}
	defer free()
	handle, _, err := createMapping.Call(uintptr(syscall.InvalidHandle), uintptr(unsafe.Pointer(attributes)), pageReadWrite, 0, sensors.SharedSize,
		uintptr(unsafe.Pointer(wide(sensors.SharedName))))
	if handle == 0 {
		return nil, nil, fmt.Errorf("pamięć współdzielona: %w", err)
	}
	address, err := syscall.MapViewOfFile(syscall.Handle(handle), mapWrite, 0, 0, sensors.SharedSize)
	if err != nil {
		syscall.CloseHandle(syscall.Handle(handle))
		return nil, nil, fmt.Errorf("pamięć współdzielona: %w", err)
	}
	view := *(*unsafe.Pointer)(unsafe.Pointer(&address))
	return unsafe.Slice((*byte)(view), sensors.SharedSize), func() {
		syscall.UnmapViewOfFile(address)
		syscall.CloseHandle(syscall.Handle(handle))
	}, nil
}

// Identify czyta nazwy płyty i procesora z rejestru.
func Identify() probe.Identity {
	var identity probe.Identity
	if key, err := winreg.Open(winreg.Machine, processorKey, winreg.View64); err == nil {
		identity.Vendor, identity.CPU = key.Text("VendorIdentifier"), key.Text("ProcessorNameString")
		key.Close()
	}
	if key, err := winreg.Open(winreg.Machine, biosKey, winreg.View64); err == nil {
		identity.Maker, identity.Board = key.Text("BaseBoardManufacturer"), key.Text("BaseBoardProduct")
		key.Close()
	}
	return identity
}

func wide(text string) *uint16 {
	pointer, _ := syscall.UTF16PtrFromString(text)
	return pointer
}
