package run

import (
	"bytes"
	"os"
	"os/exec"
)

func hide(command *exec.Cmd) { command.Env = append(os.Environ(), "LC_ALL=C.UTF-8") }

func fromConsole(output []byte) []byte { return bytes.ToValidUTF8(output, []byte("?")) }
