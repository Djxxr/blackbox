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

// Output returns the output of a command in UTF-8. Together with an error it gives what the command managed to print,
// because some report an error over one unavailable entry out of hundreds.
func Output(name string, arguments ...string) ([]byte, error) {
	return Within(limit, name, arguments...)
}

// Within works like Output but with its own time limit, e.g. for an installer.
func Within(limit time.Duration, name string, arguments ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	command := Hidden(ctx, name, arguments...)
	output, err := command.Output()
	return Decode(output), err
}

// Hidden prepares a command without a console window, for someone who wants to read the output as it comes.
func Hidden(ctx context.Context, name string, arguments ...string) *exec.Cmd {
	command := exec.CommandContext(ctx, name, arguments...)
	hide(command)
	return command
}

// Decode recognizes the encoding: Windows may write in UTF-16 or in an old code page
// in which Polish letters aren't valid UTF-8.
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
