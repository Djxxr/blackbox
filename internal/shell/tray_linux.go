package shell

import (
	"fmt"
	"math"
	"os"
	"sync"
	"time"

	"blackbox/internal/dbus"
	"blackbox/internal/language"
)

// The icon next to the clock on Linux: StatusNotifierItem with a menu over D-Bus. KDE, Xfce, Cinnamon and others show it,
// and GNOME needs the AppIndicator extension. Without any of them Blackbox simply works without an icon.

const (
	itemPath    = "/StatusNotifierItem"
	menuPath    = "/MenuBar"
	itemFace    = "org.kde.StatusNotifierItem"
	menuFace    = "com.canonical.dbusmenu"
	watcherName = "org.kde.StatusNotifierWatcher"
	watcherPath = "/StatusNotifierWatcher"
	busName     = "org.freedesktop.DBus"
	busPath     = "/org/freedesktop/DBus"
	everything  = "org.freedesktop.DBus.Properties"

	itemOpen      = 1
	itemAutostart = 2
	itemLine      = 3
	itemQuit      = 4
	tryAgain      = time.Minute
)

// showIcon keeps the icon alive until `stop` is closed, also when the desktop restarts.
func showIcon(tray Tray, stop <-chan struct{}) {
	for {
		icon := &trayIcon{tray: tray}
		if bus, err := dbus.Open(icon.answer, icon.hear); err == nil {
			icon.appear(bus)
			select {
			case <-stop:
				bus.Close()
				return
			case <-bus.Closed:
			}
		}
		select {
		case <-stop:
			return
		case <-time.After(tryAgain):
		}
	}
}

type trayIcon struct {
	tray    Tray
	mutex   sync.Mutex
	bus     *dbus.Bus
	name    string
	version uint32
}

func (i *trayIcon) appear(bus *dbus.Bus) {
	i.mutex.Lock()
	i.bus, i.name = bus, fmt.Sprintf("%s-%d-1", itemFace, os.Getpid())
	i.mutex.Unlock()
	bus.Call(busName, busPath, busName, "RequestName", "su", i.name, uint32(0))
	bus.Call(busName, busPath, busName, "AddMatch", "s", "type='signal',sender='"+busName+"',member='NameOwnerChanged',arg0='"+watcherName+"'")
	i.register()
}

func (i *trayIcon) register() {
	i.mutex.Lock()
	bus, name := i.bus, i.name
	i.mutex.Unlock()
	if bus != nil {
		bus.Call(watcherName, watcherPath, watcherName, "RegisterStatusNotifierItem", "s", name)
	}
}

// hear notices that the panel has started, because it doesn't know icons from before.
func (i *trayIcon) hear(message dbus.Message) {
	if message.Member == "NameOwnerChanged" && len(message.Body) == 3 && message.Body[0] == watcherName && message.Body[2] != "" {
		go i.register()
	}
}

func text(value string) dbus.Variant { return dbus.Variant{Type: "s", Value: value} }

func (i *trayIcon) properties() map[string]dbus.Variant {
	none := []any{}
	return map[string]dbus.Variant{
		"Category": text("Hardware"), "Id": text("blackbox"), "Title": text("Blackbox"), "Status": text("Active"), "WindowId": {Type: "i", Value: int32(0)},
		"IconName": text(""), "IconThemePath": text(""), "IconPixmap": {Type: "a(iiay)", Value: pictures()},
		"OverlayIconName": text(""), "OverlayIconPixmap": {Type: "a(iiay)", Value: none}, "AttentionIconName": text(""), "AttentionIconPixmap": {Type: "a(iiay)", Value: none},
		"ItemIsMenu": {Type: "b", Value: false}, "Menu": {Type: "o", Value: menuPath},
		"ToolTip": {Type: "(sa(iiay)ss)", Value: []any{"", none, "Blackbox", ""}},
	}
}

var menuProperties = map[string]dbus.Variant{
	"Version": {Type: "u", Value: uint32(3)}, "TextDirection": text("ltr"), "Status": text("normal"), "IconThemePath": {Type: "as", Value: []any{}},
}

func (i *trayIcon) entry(id int32) map[string]dbus.Variant {
	switch id {
	case itemOpen:
		return map[string]dbus.Variant{"label": text(language.T("Open"))}
	case itemAutostart:
		state := int32(0)
		if i.tray.Autostart() {
			state = 1
		}
		return map[string]dbus.Variant{"label": text(language.T("Start with the system")), "toggle-type": text("checkmark"), "toggle-state": {Type: "i", Value: state}}
	case itemLine:
		return map[string]dbus.Variant{"type": text("separator")}
	case itemQuit:
		return map[string]dbus.Variant{"label": text(language.T("Stop recording"))}
	}
	return map[string]dbus.Variant{"children-display": text("submenu")}
}

func dictionary(values map[string]dbus.Variant) []any {
	list := []any{}
	for name, value := range values {
		list = append(list, []any{name, value})
	}
	return list
}

var menuItems = []int32{itemOpen, itemAutostart, itemLine, itemQuit}

func (i *trayIcon) click(id int32) {
	switch id {
	case itemOpen:
		go i.tray.Open()
	case itemAutostart:
		i.tray.SetAutostart(!i.tray.Autostart())
		i.mutex.Lock()
		i.version++
		bus, version := i.bus, i.version
		i.mutex.Unlock()
		if bus != nil {
			go bus.Emit(menuPath, menuFace, "LayoutUpdated", "ui", version, int32(0))
		}
	case itemQuit:
		go i.tray.Quit()
	}
}

// argument reads one value of a call. A foreign program may send anything, so a wrong type becomes an empty value.
func argument[T any](call dbus.Message, at int) T {
	var none T
	if at < len(call.Body) {
		if value, ok := call.Body[at].(T); ok {
			return value
		}
	}
	return none
}

func (i *trayIcon) answer(call dbus.Message) (types string, values []any, problem string) {
	if call.Interface == everything {
		known := i.properties()
		if call.Path == menuPath {
			known = menuProperties
		}
		switch call.Member {
		case "Get":
			if value, ok := known[argument[string](call, 1)]; ok {
				return "v", []any{value}, ""
			}
		case "GetAll":
			return "a{sv}", []any{dictionary(known)}, ""
		}
		return "", nil, "no such property"
	}
	switch call.Path + " " + call.Member {
	case itemPath + " Activate", itemPath + " SecondaryActivate":
		go i.tray.Open()
		return "", nil, ""
	case itemPath + " ContextMenu", itemPath + " Scroll":
		return "", nil, ""
	case menuPath + " GetLayout":
		i.mutex.Lock()
		version := i.version
		i.mutex.Unlock()
		parent := argument[int32](call, 0)
		children := []any{}
		if parent == 0 {
			for _, id := range menuItems {
				children = append(children, dbus.Variant{Type: "(ia{sv}av)", Value: []any{id, dictionary(i.entry(id)), []any{}}})
			}
		}
		return "u(ia{sv}av)", []any{version, []any{parent, dictionary(i.entry(parent)), children}}, ""
	case menuPath + " GetGroupProperties":
		list := []any{}
		for _, id := range menuItems {
			list = append(list, []any{id, dictionary(i.entry(id))})
		}
		return "a(ia{sv})", []any{list}, ""
	case menuPath + " GetProperty":
		if value, ok := i.entry(argument[int32](call, 0))[argument[string](call, 1)]; ok {
			return "v", []any{value}, ""
		}
	case menuPath + " Event":
		if argument[string](call, 1) == "clicked" {
			i.click(argument[int32](call, 0))
		}
		return "", nil, ""
	case menuPath + " EventGroup":
		for _, one := range argument[[]any](call, 0) {
			if parts, ok := one.([]any); ok && len(parts) == 4 && parts[1] == "clicked" {
				if id, ok := parts[0].(int32); ok {
					i.click(id)
				}
			}
		}
		return "ai", []any{[]any{}}, ""
	case menuPath + " AboutToShow":
		return "b", []any{true}, "" // autostart may have been changed in the window
	case menuPath + " AboutToShowGroup":
		return "aiai", []any{[]any{}, []any{}}, ""
	}
	return "", nil, "no such method"
}

// pictures draws the icon in a few sizes: an orange recorder with a black trace, the same as assets/icon.svg.
var pictures = sync.OnceValue(func() []any {
	list := []any{}
	for _, size := range []int{16, 22, 24, 32, 48, 64} {
		list = append(list, []any{int32(size), int32(size), draw(size)})
	}
	return list
})

var trace = [][2]float64{{12, 34}, {22, 34}, {27, 23}, {35, 43}, {41, 30}, {44, 34}, {52, 34}}

func draw(size int) []byte {
	const (
		samples             = 4
		left, top           = 4.0, 12.0
		right, bottom       = 60.0, 52.0
		corner, half        = 9.0, 2.5
		full                = 255.0 / (samples * samples)
		red, green, blue    = 0xff, 0x5b, 0x1f
		scale, wide, ground = 64.0, 0.5, 0.0
	)
	picture := make([]byte, 0, 4*size*size)
	step := scale / float64(size)
	for y := range size {
		for x := range size {
			inside, dark := 0.0, 0.0
			for n := range samples * samples {
				px := (float64(x) + (float64(n%samples)+wide)/samples) * step
				py := (float64(y) + (float64(n/samples)+wide)/samples) * step
				dx := max(left+corner-px, px-right+corner, ground)
				dy := max(top+corner-py, py-bottom+corner, ground)
				if math.Hypot(dx, dy) > corner {
					continue
				}
				inside++
				for i := 1; i < len(trace); i++ {
					if distance(px, py, trace[i-1], trace[i]) <= half {
						dark++
						break
					}
				}
			}
			light := 0.0
			if inside > 0 {
				light = (inside - dark) / inside
			}
			picture = append(picture, byte(inside*full+wide), byte(red*light), byte(green*light), byte(blue*light))
		}
	}
	return picture
}

func distance(x, y float64, a, b [2]float64) float64 {
	dx, dy := b[0]-a[0], b[1]-a[1]
	along := min(1, max(0, ((x-a[0])*dx+(y-a[1])*dy)/(dx*dx+dy*dy)))
	return math.Hypot(x-a[0]-along*dx, y-a[1]-along*dy)
}
