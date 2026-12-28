// Package run starts system commands: without a flashing console window and with a time limit.
package run

import (
	"context"
	"encoding/binary"
	"os/exec"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

const limit = 30 * time.Second

func Output(name string, arguments ...string) ([]byte, error) {
	return Within(limit, name, arguments...)
}

func Within(limit time.Duration, name string, arguments ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	command := Hidden(ctx, name, arguments...)
	output, err := command.Output()
	return Decode(output), err
}

func Hidden(ctx context.Context, name string, arguments ...string) *exec.Cmd {
	command := exec.CommandContext(ctx, name, arguments...)
	hide(command)
	return command
}

func Decode(output []byte) []byte {
	if len(output) >= 2 && (output[0] == 0xff && output[1] == 0xfe || output[0] != 0 && output[1] == 0) {
		units := make([]uint16, len(output)/2)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(output[2*i:])
		}
		if units[0] == 0xfeff {
			units = units[1:]
		}
		return []byte(string(utf16.Decode(units)))
	}
	if utf8.Valid(output) {
		return output
	}
	return fromConsole(output)
}
