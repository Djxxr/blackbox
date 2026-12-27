package graphics

import (
	"errors"
	"fmt"
	"unsafe"
)

// ErrFixed znaczy, że karta albo sterownik nie pozwala zmieniać prędkości.
var ErrFixed = errors.New("the card's driver doesn't allow fan speed changes")

const mostGPUFans = 4

// Fans podaje, ile wentylatorów ma karta NVIDIA. Zero znaczy brak karty albo sterowania.
func (r *Reader) Fans() int {
	count := nvml.NewProc("nvmlDeviceGetNumFans")
	if r.device == 0 || count.Find() != nil || nvml.NewProc("nvmlDeviceSetFanSpeed_v2").Find() != nil || nvml.NewProc("nvmlDeviceSetDefaultFanSpeed_v2").Find() != nil {
		return 0
	}
	var number uint32
	if code, _, _ := count.Call(r.device, uintptr(unsafe.Pointer(&number))); code != 0 {
		return 0
	}
	return min(int(number), mostGPUFans)
}

// FanLimits podaje zakres, który przyjmuje karta, w procentach.
func (r *Reader) FanLimits() (least, most int) {
	var low, high uint32
	limits := nvml.NewProc("nvmlDeviceGetMinMaxFanSpeed")
	if limits.Find() != nil {
		return 30, 100
	}
	if code, _, _ := limits.Call(r.device, uintptr(unsafe.Pointer(&low)), uintptr(unsafe.Pointer(&high))); code != 0 || high == 0 || high > 100 || low > high {
		return 30, 100
	}
	return int(low), int(high)
}

// SetFan ustawia prędkość wszystkich wentylatorów karty. Własna ochrona termiczna karty działa dalej.
func (r *Reader) SetFan(percent int) error {
	set := nvml.NewProc("nvmlDeviceSetFanSpeed_v2")
	for fan := range r.Fans() {
		if code, _, _ := set.Call(r.device, uintptr(fan), uintptr(percent)); code == 3 || code == 4 {
			return ErrFixed
		} else if code != 0 {
			return fmt.Errorf("the card rejected the change, code %d", code)
		}
	}
	return nil
}

// ReleaseFan przywraca krzywą sterownika karty.
func (r *Reader) ReleaseFan() error {
	reset := nvml.NewProc("nvmlDeviceSetDefaultFanSpeed_v2")
	for fan := range r.Fans() {
		if code, _, _ := reset.Call(r.device, uintptr(fan)); code != 0 && code != 3 && code != 4 {
			return fmt.Errorf("the card didn't accept going back to its own curve, code %d", code)
		}
	}
	return nil
}
