package process

import (
	"bytes"
	"errors"
	"os"
	"strconv"
	"strings"
	"syscall"

	"blackbox/internal/meter"
)

// CanQuiet: na Linuksie zwykłe konto może obniżyć pierwszeństwo, ale nie może go już przywrócić.
const CanQuiet = false

var untouchable = names("systemd", "init", "(sd-pam)", "dbus-daemon", "dbus-broker", "dbus-broker-launch", "login", "sddm", "gdm", "lightdm",
	"Xorg", "Xwayland", "kwin_wayland", "kwin_x11", "plasmashell", "gnome-shell", "gnome-session-binary", "startplasma-wayland", "Hyprland", "sway",
	"pipewire", "wireplumber", "NetworkManager", "polkitd", "blackbox")

func names(list ...string) map[string]bool {
	set := map[string]bool{}
	for _, name := range list {
		set[strings.ToLower(name)] = true
	}
	return set
}

func alive(id meter.ID) bool {
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(int(id.PID)) + "/stat")
	if err != nil {
		return false
	}
	fields := strings.Fields(string(stat[bytes.LastIndexByte(stat, ')')+1:]))
	return len(fields) > 19 && fields[19] == strconv.FormatUint(id.Start, 10) && fields[0] != "Z"
}

func signal(id meter.ID, signal syscall.Signal) error {
	if !alive(id) || id.PID <= 1 {
		return ErrGone
	}
	return syscall.Kill(int(id.PID), signal)
}

func ask(ids []meter.ID) {
	for _, id := range ids {
		signal(id, syscall.SIGTERM)
	}
}

func kill(id meter.ID) error { return signal(id, syscall.SIGKILL) }

func IsQuiet(meter.ID) bool { return false }

func Quiet(meter.ID) (uint32, error) { return 0, errors.New("to działa tylko na Windowsie") }

func Normal(meter.ID, uint32) error { return errors.New("to działa tylko na Windowsie") }
