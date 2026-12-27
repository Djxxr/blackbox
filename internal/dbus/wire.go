// Package dbus speaks as much of D-Bus as the icon next to the clock on Linux needs: calls, answers and signals on the user's own bus.
package dbus

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
)

// Variant is a value that carries its own type. Arrays, structures and dictionary entries are all []any, and the type says which is which.
type Variant struct {
	Type  string
	Value any
}

const (
	mostNested = 32
	mostArray  = 1 << 26
)

var errShort = errors.New("a cut D-Bus message")

// next splits the first complete type off a signature.
func next(types string) (first, rest string, err error) {
	if types == "" {
		return "", "", errors.New("an empty D-Bus type")
	}
	switch types[0] {
	case 'a':
		inner, rest, err := next(types[1:])
		return "a" + inner, rest, err
	case '(', '{':
		depth := 0
		for i, c := range types {
			switch c {
			case '(', '{':
				depth++
			case ')', '}':
				if depth--; depth == 0 {
					return types[:i+1], types[i+1:], nil
				}
			}
		}
		return "", "", fmt.Errorf("an unclosed D-Bus type: %s", types)
	}
	if !strings.ContainsRune("ybnqiuxtdsogv", rune(types[0])) {
		return "", "", fmt.Errorf("an unknown D-Bus type: %s", types)
	}
	return types[:1], types[1:], nil
}

func aligned(kind byte) int {
	switch kind {
	case 'y', 'g', 'v':
		return 1
	case 'n', 'q':
		return 2
	case 'x', 't', 'd', '(', '{':
		return 8
	}
	return 4
}

type writer struct{ data []byte }

func (w *writer) pad(to int) {
	for len(w.data)%to != 0 {
		w.data = append(w.data, 0)
	}
}

func (w *writer) number(value uint32) {
	w.pad(4)
	w.data = binary.LittleEndian.AppendUint32(w.data, value)
}

// write adds values of the given types one after another.
func (w *writer) write(types string, values []any) error {
	for _, value := range values {
		kind, rest, err := next(types)
		if err != nil {
			return err
		}
		if err := w.one(kind, value); err != nil {
			return err
		}
		types = rest
	}
	if types != "" {
		return fmt.Errorf("no value for %s", types)
	}
	return nil
}

func (w *writer) one(kind string, value any) error {
	wrong := fmt.Errorf("%T isn't %s", value, kind)
	w.pad(aligned(kind[0]))
	switch kind[0] {
	case 'y':
		number, ok := value.(byte)
		if !ok {
			return wrong
		}
		w.data = append(w.data, number)
	case 'b':
		on, ok := value.(bool)
		if !ok {
			return wrong
		}
		number := uint32(0)
		if on {
			number = 1
		}
		w.number(number)
	case 'i':
		number, ok := value.(int32)
		if !ok {
			return wrong
		}
		w.number(uint32(number))
	case 'u':
		number, ok := value.(uint32)
		if !ok {
			return wrong
		}
		w.number(number)
	case 's', 'o':
		text, ok := value.(string)
		if !ok {
			return wrong
		}
		w.number(uint32(len(text)))
		w.data = append(append(w.data, text...), 0)
	case 'g':
		text, ok := value.(string)
		if !ok {
			return wrong
		}
		w.data = append(append(append(w.data, byte(len(text))), text...), 0)
	case 'v':
		variant, ok := value.(Variant)
		if !ok {
			return wrong
		}
		if err := w.one("g", variant.Type); err != nil {
			return err
		}
		return w.one(variant.Type, variant.Value)
	case 'a':
		w.number(0)
		place := len(w.data) - 4
		w.pad(aligned(kind[1]))
		start := len(w.data)
		if bytes, ok := value.([]byte); ok && kind == "ay" {
			w.data = append(w.data, bytes...)
		} else {
			list, ok := value.([]any)
			if !ok {
				return wrong
			}
			for _, item := range list {
				if err := w.one(kind[1:], item); err != nil {
					return err
				}
			}
		}
		binary.LittleEndian.PutUint32(w.data[place:], uint32(len(w.data)-start))
	case '(', '{':
		list, ok := value.([]any)
		if !ok {
			return wrong
		}
		return w.write(kind[1:len(kind)-1], list)
	default:
		return fmt.Errorf("writing %s isn't needed", kind)
	}
	return nil
}

type reader struct {
	data   []byte
	at     int
	order  binary.ByteOrder
	nested int
}

func (r *reader) take(size int) ([]byte, error) {
	if size < 0 || size > len(r.data)-r.at {
		return nil, errShort
	}
	r.at += size
	return r.data[r.at-size : r.at], nil
}

func (r *reader) pad(to int) error {
	_, err := r.take((to - r.at%to) % to)
	return err
}

func (r *reader) number() (uint32, error) {
	if err := r.pad(4); err != nil {
		return 0, err
	}
	bytes, err := r.take(4)
	if err != nil {
		return 0, err
	}
	return r.order.Uint32(bytes), nil
}

func (r *reader) read(types string) ([]any, error) {
	values := []any{}
	for types != "" {
		kind, rest, err := next(types)
		if err != nil {
			return nil, err
		}
		value, err := r.one(kind)
		if err != nil {
			return nil, err
		}
		values, types = append(values, value), rest
	}
	return values, nil
}

func (r *reader) one(kind string) (any, error) {
	if r.nested++; r.nested > mostNested {
		return nil, errors.New("a D-Bus message nested too deep")
	}
	defer func() { r.nested-- }()
	if err := r.pad(aligned(kind[0])); err != nil {
		return nil, err
	}
	switch kind[0] {
	case 'y':
		bytes, err := r.take(1)
		if err != nil {
			return nil, err
		}
		return bytes[0], nil
	case 'n', 'q':
		bytes, err := r.take(2)
		if err != nil {
			return nil, err
		}
		return r.order.Uint16(bytes), nil
	case 'b', 'i', 'u':
		number, err := r.number()
		if err != nil {
			return nil, err
		}
		switch kind[0] {
		case 'b':
			return number != 0, nil
		case 'i':
			return int32(number), nil
		}
		return number, nil
	case 'x', 't', 'd':
		bytes, err := r.take(8)
		if err != nil {
			return nil, err
		}
		number := r.order.Uint64(bytes)
		if kind[0] == 'd' {
			return math.Float64frombits(number), nil
		}
		return number, nil
	case 's', 'o':
		length, err := r.number()
		if err != nil {
			return nil, err
		}
		bytes, err := r.take(int(length) + 1)
		if err != nil {
			return nil, err
		}
		return string(bytes[:length]), nil
	case 'g':
		length, err := r.take(1)
		if err != nil {
			return nil, err
		}
		size := int(length[0])
		bytes, err := r.take(size + 1)
		if err != nil {
			return nil, err
		}
		return string(bytes[:size]), nil
	case 'v':
		inner, err := r.one("g")
		if err != nil {
			return nil, err
		}
		kind, rest, err := next(inner.(string))
		if err != nil || rest != "" {
			return nil, errors.New("a D-Bus variant with a wrong type")
		}
		value, err := r.one(kind)
		return Variant{kind, value}, err
	case 'a':
		length, err := r.number()
		if err != nil {
			return nil, err
		}
		if err := r.pad(aligned(kind[1])); err != nil {
			return nil, err
		}
		end := r.at + int(length)
		if length > mostArray || end > len(r.data) {
			return nil, errShort
		}
		if kind == "ay" {
			return r.take(int(length))
		}
		list := []any{}
		for r.at < end {
			value, err := r.one(kind[1:])
			if err != nil {
				return nil, err
			}
			list = append(list, value)
		}
		return list, nil
	}
	return r.read(kind[1 : len(kind)-1])
}
