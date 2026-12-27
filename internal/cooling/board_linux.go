package cooling

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"blackbox/internal/sensors"
)

// Na Linuksie układ rozpoznaje jądro. Lista jest zamknięta, bo nie każdy plik pwm steruje wentylatorem:
// amdgpu ma własny sposób, a w laptopach pwm potrafi należeć do firmware'u.
var driven = regexp.MustCompile(`^(nct6\d{3}|it8\d{3,4}|f718\d{2}[a-z]*|nzxtsmart2|corsaircpro|corsairpsu|d5next|quadro|octo|w836\d{2}[a-z]*)$`)

type sysfs struct {
	root     string
	reader   func() []sensors.Reading
	chips    map[string]string // nazwa układu → katalog
	channels []Channel
	origin   map[string][2]string // złącze → pierwotne pwm_enable i pwm
}

func openBoard() (Board, error) { return openSysfs("/sys/class/hwmon", nativeReadings) }

func nativeReadings() []sensors.Reading {
	readings, _ := sensors.New().Read(false)
	return readings
}

var pwmFile = regexp.MustCompile(`^pwm(\d)$`)

func openSysfs(root string, reader func() []sensors.Reading) (*sysfs, error) {
	s := &sysfs{root: root, reader: reader, chips: map[string]string{}, origin: map[string][2]string{}}
	hasCard := slices.ContainsFunc(reader(), func(reading sensors.Reading) bool {
		return reading.Part == sensors.GPU && reading.Kind == sensors.Temperature
	})
	chips, _ := filepath.Glob(root + "/hwmon*")
	for _, chip := range chips {
		name := content(chip + "/name")
		if !driven.MatchString(name) || s.chips[name] != "" {
			continue
		}
		s.chips[name] = chip
		entries, _ := os.ReadDir(chip)
		for _, entry := range entries {
			match := pwmFile.FindStringSubmatch(entry.Name())
			if match == nil {
				continue
			}
			enable := content(chip + "/pwm" + match[1] + "_enable")
			if enable == "" { // bez tego pliku nie byłoby jak oddać sterowania
				continue
			}
			label := content(chip + "/fan" + match[1] + "_label")
			if label == "" {
				label = "Fan " + match[1]
			}
			id := name + ":pwm" + match[1]
			role := guess(label)
			if role == RoleOther && match[1] == "2" && strings.HasPrefix(name, "nct6") { // tu producenci zwykle podłączają CPU
				role = RoleCPU
			}
			s.channels = append(s.channels, Channel{ID: id, Name: label, Role: role, Graphics: hasCard})
			s.origin[id] = [2]string{enable, content(chip + "/pwm" + match[1])}
		}
	}
	if len(s.channels) == 0 {
		return nil, errors.New("jądro nie pokazuje tu żadnego wentylatora do sterowania. Często pomaga moduł nct6775 albo it87")
	}
	return s, nil
}

func content(path string) string {
	text, _ := os.ReadFile(path)
	return strings.TrimSpace(string(text))
}

func (s *sysfs) Name() string {
	names := []string{}
	for name := range s.chips {
		names = append(names, name)
	}
	slices.Sort(names)
	return strings.Join(names, ", ")
}
func (s *sysfs) Channels() []Channel { return s.channels }

// file prowadzi do pliku złącza. Identyfikator pochodzi z listy, którą zrobił ten sam proces.
func (s *sysfs) file(id, suffix string) (string, error) {
	name, pwm, _ := strings.Cut(id, ":")
	if _, known := s.origin[id]; !known {
		return "", errors.New("nieznane złącze")
	}
	return s.chips[name] + "/" + pwm + suffix, nil
}

func (s *sysfs) Read() (Now, error) {
	now := Now{Temperatures: Temperatures(s.reader()), RPM: map[string]int{}, Duty: map[string]float64{}}
	for id := range s.origin {
		path, _ := s.file(id, "")
		value, err := strconv.ParseFloat(content(path), 64)
		if err != nil {
			return now, fmt.Errorf("%s nie odpowiada", id)
		}
		if content(path+"_enable") == "1" {
			now.Duty[id] = value * 100 / 255
		}
		name, pwm, _ := strings.Cut(id, ":")
		if rpm, err := strconv.Atoi(content(s.chips[name] + "/fan" + strings.TrimPrefix(pwm, "pwm") + "_input")); err == nil {
			now.RPM[id] = rpm
		}
	}
	return now, nil
}

func (s *sysfs) Set(id string, percent float64) error {
	path, err := s.file(id, "")
	if err != nil {
		return err
	}
	if !(percent >= 0 && percent <= 100) {
		return errors.New("zła prędkość")
	}
	value := strconv.Itoa(int(percent*255/100 + 0.5))
	if content(path+"_enable") != "1" {
		if err := os.WriteFile(path+"_enable", []byte("1"), 0); err != nil {
			return err
		}
	}
	return os.WriteFile(path, []byte(value), 0)
}

func (s *sysfs) Release() error { return restoreSysfs(s.root, s.origin) }

func (s *sysfs) Memory() []byte {
	text, _ := json.Marshal(s.origin)
	return text
}

// restoreSysfs szuka układów po nazwie, bo numer hwmon mógł się w międzyczasie zmienić.
func restoreSysfs(root string, origin map[string][2]string) error {
	chips, _ := filepath.Glob(root + "/hwmon*")
	var errs []error
	for id, state := range origin {
		name, pwm, _ := strings.Cut(id, ":")
		if !driven.MatchString(name) || !pwmFile.MatchString(pwm) {
			errs = append(errs, errors.New("zły zapis stanu"))
			continue
		}
		at := slices.IndexFunc(chips, func(chip string) bool { return content(chip+"/name") == name })
		if at < 0 {
			errs = append(errs, fmt.Errorf("układ %s zniknął", name))
			continue
		}
		path := chips[at] + "/" + pwm
		if content(path+"_enable") == state[0] && state[0] != "1" {
			continue // nietknięte
		}
		os.WriteFile(path, []byte(state[1]), 0)
		if err := os.WriteFile(path+"_enable", []byte(state[0]), 0); err != nil {
			// Lepszy jest wyjący wentylator niż stojący.
			errs = append(errs, err, os.WriteFile(path, []byte("255"), 0))
		}
	}
	return errors.Join(errs...)
}

func prepareRestore(memory []byte) (func() error, error) {
	var origin map[string][2]string
	if err := json.Unmarshal(memory, &origin); err != nil {
		return nil, err
	}
	return func() error { return restoreSysfs("/sys/class/hwmon", origin) }, nil
}
