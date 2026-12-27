package run

import (
	"bytes"
	"os"
	"os/exec"
)

// hide ustawia stały język, bo wyniki poleceń czyta program, a nie człowiek.
func hide(command *exec.Cmd) { command.Env = append(os.Environ(), "LC_ALL=C.UTF-8") }

func fromConsole(output []byte) []byte { return bytes.ToValidUTF8(output, []byte("?")) }
