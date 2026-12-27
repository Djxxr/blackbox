package run

import (
	"bytes"
	"os"
	"os/exec"
)

// hide sets a fixed language, because a program reads the output of commands, not a person.
func hide(command *exec.Cmd) { command.Env = append(os.Environ(), "LC_ALL=C.UTF-8") }

func fromConsole(output []byte) []byte { return bytes.ToValidUTF8(output, []byte("?")) }
