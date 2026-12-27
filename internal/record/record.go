// Package record zapisuje pomiary do plików dziennych, tylko dopisując na końcu.
//
// Każda ramka ma długość i sumę kontrolną. Po nagłym zaniku prądu ginie najwyżej ostatnia ramka,
// a cała reszta dnia daje się odczytać. Nazwy programów są zapisane raz na plik, więc próbka
// zajmuje kilkadziesiąt bajtów.
package record

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	magic      = "SKRZYNKA1\n"
	extension  = ".zapis"
	dayLayout  = "2006-01-02"
	frameName  = 1
	frameData  = 2
	frameSense = 3 // odczyty czujników; starsze wersje pomijają nieznane ramki
	frameNet   = 4
	headSize   = 6
	maxPayload = 4096
	syncEvery  = 10 * time.Second
)

// Proc to zużycie jednego programu, zsumowane ze wszystkich jego procesów.
type Proc struct {
	Name string `json:"name"`
	CPU  uint16 `json:"cpu"`  // promile całego procesora
	Mem  uint32 `json:"mem"`  // MB
	Disk uint32 `json:"disk"` // KB/s, odczyt i zapis razem
}

// Sample to stan komputera w jednej chwili. Udziały są w promilach.
type Sample struct {
	Time    int64 // milisekundy od 1970 roku
	CPU     uint16
	Mem     uint16
	Disk    uint16
	GPU     uint16 // NoGPU, gdy nie da się zmierzyć
	GPUTemp uint8
	NetIn   uint32 // KB/s
	NetOut  uint32
	Lag     uint16 // o ile milisekund spóźnił się sam pomiar
	Front   string // program na pierwszym planie, bez tytułu okna
	Procs   []Proc
}

// NoGPU oznacza brak pomiaru karty graficznej.
const NoGPU = 0xffff

type Log struct {
	directory string
	mutex     sync.Mutex
	file      *os.File
	day       string
	names     map[string]uint16
	synced    time.Time
}

func Open(directory string) (*Log, error) {
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return nil, err
	}
	return &Log{directory: directory}, nil
}

// Value to odczyt jednego czujnika. ID opisuje go w całości, więc nie trzeba osobnego słownika.
type Value struct {
	ID    string
	Value float32
}

const mostValues = 400 // tyle na pewno mieści się w jednej ramce

// AppendSensors zapisuje odczyty z jednej chwili.
func (l *Log) AppendSensors(at int64, values []Value) error {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	if err := l.ready(at); err != nil {
		return err
	}
	var buffer []byte
	payload := binary.LittleEndian.AppendUint64([]byte{frameSense}, uint64(at))
	for _, value := range values[:min(len(values), mostValues)] {
		id, next, err := l.name(buffer, value.ID)
		if err != nil {
			return err
		}
		buffer = next
		payload = binary.LittleEndian.AppendUint16(payload, id)
		payload = binary.LittleEndian.AppendUint32(payload, math.Float32bits(value.Value))
	}
	return l.write(frame(buffer, payload))
}

func (l *Log) Append(sample Sample) error {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	if err := l.ready(sample.Time); err != nil {
		return err
	}
	buffer := make([]byte, 0, 512)
	front, buffer, err := l.name(buffer, sample.Front)
	if err != nil {
		return err
	}
	ids := make([]uint16, len(sample.Procs))
	for i, proc := range sample.Procs {
		if ids[i], buffer, err = l.name(buffer, proc.Name); err != nil {
			return err
		}
	}
	return l.write(frame(buffer, encode(sample, front, ids)))
}

// ready otwiera plik właściwego dnia.
func (l *Log) ready(at int64) error {
	if day := dayOf(at); l.file == nil || l.day != day {
		return l.turnTo(day)
	}
	return nil
}

func (l *Log) write(buffer []byte) error {
	if _, err := l.file.Write(buffer); err != nil {
		l.close()
		return err
	}
	if time.Since(l.synced) >= syncEvery {
		l.synced = time.Now()
		return l.file.Sync()
	}
	return nil
}

func (l *Log) Close() {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	l.close()
}

func (l *Log) close() {
	if l.file != nil {
		l.file.Sync()
		l.file.Close()
		l.file = nil
	}
}

// turnTo otwiera plik dnia i odcina urwany koniec, jeśli poprzedni zapis nie zdążył się skończyć.
func (l *Log) turnTo(day string) error {
	l.close()
	file, err := os.OpenFile(l.path(day), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	names := []string{""}
	good, err := scan(file, &names, visitor{})
	if err != nil {
		file.Close()
		return err
	}
	if good == 0 {
		if _, err := file.WriteAt([]byte(magic), 0); err != nil {
			file.Close()
			return err
		}
		good = int64(len(magic))
	}
	if err := errors.Join(file.Truncate(good), seek(file, good)); err != nil {
		file.Close()
		return err
	}
	l.file, l.day = file, day
	l.names = make(map[string]uint16, len(names))
	for id, name := range names {
		l.names[name] = uint16(id)
	}
	return nil
}

func (l *Log) name(buffer []byte, name string) (uint16, []byte, error) {
	if id, known := l.names[name]; known {
		return id, buffer, nil
	}
	if len(l.names) > 0xfffe {
		return 0, buffer, nil
	}
	if len(name) > 200 {
		name = name[:200]
	}
	id := uint16(len(l.names))
	l.names[name] = id
	return id, frame(buffer, append([]byte{frameName}, name...)), nil
}

// Read podaje kolejne próbki z przedziału [from, to]. Zwrócenie false kończy czytanie.
func (l *Log) Read(from, to int64, visit func(Sample) bool) error {
	return l.ReadAll(from, to, visit, nil)
}

// ReadAll podaje próbki i odczyty czujników w kolejności zapisu. Niepotrzebną funkcję można pominąć.
func (l *Log) ReadAll(from, to int64, visit func(Sample) bool, sense func(at int64, values []Value) bool) error {
	return l.read(from, to, visitor{sample: visit, sense: sense})
}

// ReadNet podaje kolejne próby połączenia z przedziału [from, to].
func (l *Log) ReadNet(from, to int64, visit func(Net) bool) error {
	return l.read(from, to, visitor{net: visit})
}

// visitor to funkcje, które dostają ramki. Pusta pomija swój rodzaj ramek.
type visitor struct {
	sample func(Sample) bool
	sense  func(at int64, values []Value) bool
	net    func(Net) bool
}

func (l *Log) read(from, to int64, visit visitor) error {
	days, err := l.days()
	if err != nil {
		return err
	}
	first, last := dayOf(from), dayOf(to)
	for _, day := range days {
		if day < first || day > last {
			continue
		}
		file, err := os.Open(l.path(day))
		if err != nil {
			return err
		}
		goOn := true
		names := []string{""}
		var limited visitor
		if visit.sample != nil {
			limited.sample = func(sample Sample) bool {
				if sample.Time < from {
					return true
				}
				goOn = sample.Time <= to && visit.sample(sample)
				return goOn
			}
		}
		if visit.sense != nil {
			limited.sense = func(at int64, values []Value) bool {
				if at < from {
					return true
				}
				goOn = at <= to && visit.sense(at, values)
				return goOn
			}
		}
		if visit.net != nil {
			limited.net = func(net Net) bool {
				if net.Time < from {
					return true
				}
				goOn = net.Time <= to && visit.net(net)
				return goOn
			}
		}
		_, err = scan(file, &names, limited)
		file.Close()
		if err != nil {
			return err
		}
		if !goOn {
			return nil
		}
	}
	return nil
}

// First zwraca czas najstarszej próbki albo 0.
func (l *Log) First() int64 {
	var first int64
	l.Read(0, time.Now().UnixMilli(), func(sample Sample) bool {
		first = sample.Time
		return false
	})
	return first
}

// Forget usuwa pliki dni starszych niż podana data.
func (l *Log) Forget(before time.Time) error {
	days, err := l.days()
	if err != nil {
		return err
	}
	limit := dayOf(before.UnixMilli())
	for _, day := range days {
		if day < limit {
			err = errors.Join(err, os.Remove(l.path(day)))
		}
	}
	return err
}

// Erase usuwa wszystkie nagrania. Następna próbka zacznie nowy plik.
func (l *Log) Erase() error {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	l.close()
	l.day = ""
	days, err := l.days()
	for _, day := range days {
		err = errors.Join(err, os.Remove(l.path(day)))
	}
	return err
}

func (l *Log) days() ([]string, error) {
	entries, err := os.ReadDir(l.directory)
	if err != nil {
		return nil, err
	}
	var days []string
	for _, entry := range entries {
		day, found := strings.CutSuffix(entry.Name(), extension)
		if _, err := time.Parse(dayLayout, day); found && err == nil {
			days = append(days, day)
		}
	}
	sort.Strings(days)
	return days, nil
}

func (l *Log) path(day string) string {
	return filepath.Join(l.directory, day+extension)
}

// scan czyta ramki do pierwszej uszkodzonej i zwraca miejsce, w którym kończą się dobre.
func scan(file *os.File, names *[]string, visit visitor) (int64, error) {
	reader := bufio.NewReaderSize(file, 1<<16)
	head := make([]byte, len(magic))
	if _, err := io.ReadFull(reader, head); err != nil {
		return 0, nil // pusty albo urwany na samym początku
	}
	if string(head) != magic {
		return 0, fmt.Errorf("%s: nieznany format pliku", file.Name())
	}
	good := int64(len(magic))
	payload := make([]byte, maxPayload)
	for {
		if _, err := io.ReadFull(reader, head[:headSize]); err != nil {
			return good, nil
		}
		size := int(binary.LittleEndian.Uint16(head))
		if size == 0 || size > maxPayload {
			return good, nil
		}
		if _, err := io.ReadFull(reader, payload[:size]); err != nil {
			return good, nil
		}
		if crc32.ChecksumIEEE(payload[:size]) != binary.LittleEndian.Uint32(head[2:]) {
			return good, nil
		}
		good += int64(headSize + size)
		switch payload[0] {
		case frameName:
			*names = append(*names, string(payload[1:size]))
		case frameData:
			if visit.sample == nil {
				continue
			}
			if sample, ok := decode(payload[1:size], *names); ok && !visit.sample(sample) {
				return good, nil
			}
		case frameSense:
			if visit.sense == nil {
				continue
			}
			if at, values, ok := decodeSensors(payload[1:size], *names); ok && !visit.sense(at, values) {
				return good, nil
			}
		case frameNet:
			if visit.net == nil {
				continue
			}
			if net, ok := decodeNet(payload[1:size]); ok && !visit.net(net) {
				return good, nil
			}
		}
	}
}

func frame(buffer, payload []byte) []byte {
	buffer = binary.LittleEndian.AppendUint16(buffer, uint16(len(payload)))
	buffer = binary.LittleEndian.AppendUint32(buffer, crc32.ChecksumIEEE(payload))
	return append(buffer, payload...)
}

func encode(s Sample, front uint16, ids []uint16) []byte {
	order := binary.LittleEndian
	out := []byte{frameData}
	out = order.AppendUint64(out, uint64(s.Time))
	for _, value := range []uint16{s.CPU, s.Mem, s.Disk, s.GPU, s.Lag, front} {
		out = order.AppendUint16(out, value)
	}
	out = append(out, s.GPUTemp)
	out = binary.AppendUvarint(out, uint64(s.NetIn))
	out = binary.AppendUvarint(out, uint64(s.NetOut))
	for i, proc := range s.Procs {
		out = binary.AppendUvarint(out, uint64(ids[i]))
		out = binary.AppendUvarint(out, uint64(proc.CPU))
		out = binary.AppendUvarint(out, uint64(proc.Mem))
		out = binary.AppendUvarint(out, uint64(proc.Disk))
	}
	return out
}

func decode(data []byte, names []string) (Sample, bool) {
	const fixed = 8 + 6*2 + 1
	if len(data) < fixed {
		return Sample{}, false
	}
	order := binary.LittleEndian
	field := func(i int) uint16 { return order.Uint16(data[8+2*i:]) }
	name := func(id uint64) string {
		if id < uint64(len(names)) {
			return names[id]
		}
		return ""
	}
	sample := Sample{
		Time: int64(order.Uint64(data)), CPU: field(0), Mem: field(1), Disk: field(2), GPU: field(3),
		Lag: field(4), Front: name(uint64(field(5))), GPUTemp: data[fixed-1],
	}
	rest := data[fixed:]
	next := func() (uint64, bool) {
		value, size := binary.Uvarint(rest)
		if size <= 0 {
			return 0, false
		}
		rest = rest[size:]
		return value, true
	}
	in, okIn := next()
	out, okOut := next()
	if !okIn || !okOut {
		return Sample{}, false
	}
	sample.NetIn, sample.NetOut = uint32(in), uint32(out)
	for len(rest) > 0 {
		id, ok1 := next()
		cpu, ok2 := next()
		mem, ok3 := next()
		disk, ok4 := next()
		if !(ok1 && ok2 && ok3 && ok4) {
			return Sample{}, false
		}
		sample.Procs = append(sample.Procs, Proc{name(id), uint16(cpu), uint32(mem), uint32(disk)})
	}
	return sample, true
}

func decodeSensors(data []byte, names []string) (int64, []Value, bool) {
	if len(data) < 8 || (len(data)-8)%6 != 0 {
		return 0, nil, false
	}
	values := make([]Value, 0, (len(data)-8)/6)
	for rest := data[8:]; len(rest) > 0; rest = rest[6:] {
		if id := int(binary.LittleEndian.Uint16(rest)); id > 0 && id < len(names) {
			values = append(values, Value{names[id], math.Float32frombits(binary.LittleEndian.Uint32(rest[2:]))})
		}
	}
	return int64(binary.LittleEndian.Uint64(data)), values, true
}

func dayOf(milliseconds int64) string {
	return time.UnixMilli(milliseconds).UTC().Format(dayLayout)
}

func seek(file *os.File, offset int64) error {
	_, err := file.Seek(offset, io.SeekStart)
	return err
}
