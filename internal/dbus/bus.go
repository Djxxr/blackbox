//go:build linux

package dbus

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	call     = 1
	answer   = 2
	failure  = 3
	signal   = 4
	silent   = 1 // the caller doesn't wait for an answer
	mostBody = 1 << 27
	patience = 5 * time.Second

	fieldPath      = 1
	fieldInterface = 2
	fieldMember    = 3
	fieldError     = 4
	fieldReply     = 5
	fieldTarget    = 6
	fieldSender    = 7
	fieldTypes     = 8

	daemon     = "org.freedesktop.DBus"
	daemonPath = "/org/freedesktop/DBus"
)

// Message is a call or signal that came from another program.
type Message struct {
	Path, Interface, Member, Sender string
	Body                            []any
	kind, flags                     byte
	serial, reply                   uint32
	failed                          string
}

// Handler answers calls. An empty error text means success.
type Handler func(call Message) (types string, values []any, problem string)

// Bus is a connection with the user's bus.
type Bus struct {
	connection net.Conn
	handler    Handler
	signals    func(Message)
	mutex      sync.Mutex
	serial     uint32
	waiting    map[uint32]chan Message
	Closed     chan struct{}
}

// Open connects with the bus of the desktop.
func Open(handler Handler, signals func(Message)) (*Bus, error) {
	address := os.Getenv("DBUS_SESSION_BUS_ADDRESS")
	if address == "" {
		address = fmt.Sprintf("unix:path=/run/user/%d/bus", os.Getuid())
	}
	connection, err := dial(address)
	if err != nil {
		return nil, err
	}
	b := &Bus{connection: connection, handler: handler, signals: signals, waiting: map[uint32]chan Message{}, Closed: make(chan struct{})}
	if err := b.introduce(); err != nil {
		connection.Close()
		return nil, err
	}
	go b.listen()
	if _, err := b.Call(daemon, daemonPath, daemon, "Hello", ""); err != nil {
		connection.Close()
		return nil, err
	}
	return b, nil
}

func dial(addresses string) (net.Conn, error) {
	err := errors.New("there is no D-Bus here")
	for _, address := range strings.Split(addresses, ";") {
		options, ok := strings.CutPrefix(address, "unix:")
		if !ok {
			continue
		}
		for _, option := range strings.Split(options, ",") {
			key, value, _ := strings.Cut(option, "=")
			if value, _ = url.PathUnescape(value); key == "abstract" {
				value = "@" + value
			} else if key != "path" {
				continue
			}
			var connection net.Conn
			if connection, err = net.DialTimeout("unix", value, patience); err == nil {
				return connection, nil
			}
		}
	}
	return nil, err
}

func (b *Bus) introduce() error {
	b.connection.SetDeadline(time.Now().Add(patience))
	defer b.connection.SetDeadline(time.Time{})
	if _, err := fmt.Fprintf(b.connection, "\x00AUTH EXTERNAL %s\r\n", hex.EncodeToString([]byte(strconv.Itoa(os.Getuid())))); err != nil {
		return err
	}
	line, one := []byte{}, make([]byte, 1)
	for !strings.HasSuffix(string(line), "\r\n") { // byte by byte, because messages follow right after
		if _, err := b.connection.Read(one); err != nil {
			return err
		}
		if line = append(line, one[0]); len(line) > 1024 {
			return errors.New("D-Bus answered with something strange")
		}
	}
	if !strings.HasPrefix(string(line), "OK ") {
		return errors.New("D-Bus didn't let Blackbox in")
	}
	_, err := io.WriteString(b.connection, "BEGIN\r\n")
	return err
}

func (b *Bus) Close() { b.connection.Close() }

type field struct {
	code  byte
	kind  string
	value any
}

func (b *Bus) send(kind, flags byte, fields []field, types string, values []any, expect chan Message) error {
	var body writer
	if err := body.write(types, values); err != nil {
		return err
	}
	if types != "" {
		fields = append(fields, field{fieldTypes, "g", types})
	}
	list := []any{}
	for _, one := range fields {
		list = append(list, []any{one.code, Variant{one.kind, one.value}})
	}
	b.mutex.Lock()
	defer b.mutex.Unlock()
	b.serial++
	head := writer{data: []byte{'l', kind, flags, 1}}
	head.number(uint32(len(body.data)))
	head.number(b.serial)
	if err := head.one("a(yv)", list); err != nil {
		return err
	}
	head.pad(8)
	if expect != nil {
		b.waiting[b.serial] = expect
	}
	b.connection.SetWriteDeadline(time.Now().Add(patience))
	_, err := b.connection.Write(append(head.data, body.data...))
	return err
}

// Call asks another program and waits for the answer.
func (b *Bus) Call(target, path, face, member, types string, values ...any) ([]any, error) {
	expect := make(chan Message, 1)
	if err := b.send(call, 0, []field{{fieldPath, "o", path}, {fieldTarget, "s", target}, {fieldInterface, "s", face}, {fieldMember, "s", member}}, types, values, expect); err != nil {
		return nil, err
	}
	select {
	case message := <-expect:
		if message.kind == failure {
			return nil, errors.New(message.failed)
		}
		return message.Body, nil
	case <-b.Closed:
		return nil, errors.New("D-Bus closed the connection")
	case <-time.After(patience):
		return nil, errors.New("D-Bus didn't answer")
	}
}

// Emit sends a signal to everyone who listens.
func (b *Bus) Emit(path, face, member, types string, values ...any) error {
	return b.send(signal, silent, []field{{fieldPath, "o", path}, {fieldInterface, "s", face}, {fieldMember, "s", member}}, types, values, nil)
}

func (b *Bus) listen() {
	defer close(b.Closed)
	defer b.connection.Close()
	for {
		message, err := receive(b.connection)
		if err != nil {
			return
		}
		switch message.kind {
		case answer, failure:
			b.mutex.Lock()
			expect := b.waiting[message.reply]
			delete(b.waiting, message.reply)
			b.mutex.Unlock()
			if expect != nil {
				expect <- message
			}
		case signal:
			if b.signals != nil {
				b.signals(message)
			}
		case call:
			go b.respond(message)
		}
	}
}

func (b *Bus) respond(message Message) {
	types, values, problem := b.handler(message)
	if message.flags&silent != 0 {
		return
	}
	back := []field{{fieldReply, "u", message.serial}, {fieldTarget, "s", message.Sender}}
	if problem != "" {
		b.send(failure, silent, append(back, field{fieldError, "s", "org.freedesktop.DBus.Error.Failed"}), "s", []any{problem}, nil)
		return
	}
	b.send(answer, silent, back, types, values, nil)
}

func receive(from io.Reader) (Message, error) {
	var message Message
	start := make([]byte, 16)
	if _, err := io.ReadFull(from, start); err != nil {
		return message, err
	}
	var order binary.ByteOrder = binary.LittleEndian
	if start[0] == 'B' {
		order = binary.BigEndian
	}
	body, fields := order.Uint32(start[4:]), order.Uint32(start[12:])
	if body > mostBody || fields > mostArray {
		return message, errors.New("a D-Bus message is too large")
	}
	head := (16 + int(fields) + 7) &^ 7
	data := make([]byte, head+int(body))
	copy(data, start)
	if _, err := io.ReadFull(from, data[16:]); err != nil {
		return message, err
	}
	message.kind, message.flags, message.serial = start[1], start[2], order.Uint32(start[8:])
	list, err := (&reader{data: data[:head], at: 12, order: order}).one("a(yv)")
	if err != nil {
		return message, err
	}
	types := ""
	for _, one := range list.([]any) {
		pair := one.([]any)
		value := pair[1].(Variant).Value
		text, _ := value.(string)
		switch pair[0].(byte) {
		case fieldPath:
			message.Path = text
		case fieldInterface:
			message.Interface = text
		case fieldMember:
			message.Member = text
		case fieldError:
			message.failed = text
		case fieldSender:
			message.Sender = text
		case fieldTypes:
			types = text
		case fieldReply:
			message.reply, _ = value.(uint32)
		}
	}
	message.Body, err = (&reader{data: data[head:], order: order}).read(types)
	return message, err
}
