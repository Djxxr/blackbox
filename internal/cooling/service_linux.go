package cooling

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"blackbox/internal/service"
)

const (
	directory  = "/var/lib/blackbox-cooling"
	program    = "/usr/local/lib/blackbox/blackbox-cooling"
	unitName   = "blackbox-cooling.service"
	unitPath   = "/etc/systemd/system/" + unitName
	socketPath = "/run/blackbox-cooling/socket"
	markFile   = "steruje"
	failFile   = "blad"
	userFile   = "konto"
	unit       = `[Unit]
Description=Blackbox Cooling, wentylatory i pompa
After=multi-user.target

[Service]
ExecStart=` + program + ` ` + CommandService + `
Restart=no
RuntimeDirectory=blackbox-cooling
StateDirectory=blackbox-cooling
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateNetwork=yes
RestrictAddressFamilies=AF_UNIX
ReadWritePaths=/sys/class/hwmon /sys/devices
TimeoutStopSec=10

[Install]
WantedBy=multi-user.target
`
)

func Status() service.Status {
	if _, err := os.Stat(unitPath); err != nil {
		return service.Missing
	}
	if exec.Command("systemctl", "is-active", "--quiet", unitName).Run() == nil {
		return service.Running
	}
	return service.Stopped
}

func LastFailure() string { return content(filepath.Join(directory, failFile)) }

func User() (string, error) { return strconv.Itoa(os.Getuid()), nil }

func Command(name string, arguments []string) error {
	if name == CommandRemove {
		exec.Command("systemctl", "disable", "--now", unitName).Run()
		err := os.Remove(unitPath)
		exec.Command("systemctl", "daemon-reload").Run()
		os.Remove(program)
		os.Remove(filepath.Dir(program))
		for _, file := range []string{markFile, failFile, userFile, configName} {
			os.Remove(filepath.Join(directory, file))
		}
		os.Remove(directory)
		return err
	}
	if len(arguments) != 1 {
		return errors.New("nie wiadomo, dla kogo jest sterowanie")
	}
	if _, err := strconv.ParseUint(arguments[0], 10, 31); err != nil {
		return errors.New("nie wiadomo, dla kogo jest sterowanie")
	}
	if _, err := exec.LookPath("systemctl"); err != nil {
		return errors.New("sterowanie na Linuksie wymaga systemd")
	}
	exec.Command("systemctl", "stop", unitName).Run()
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(program), 0o755); err != nil {
		return err
	}
	if err := copySelf(program); err != nil {
		return err
	}
	os.Remove(filepath.Join(directory, markFile))
	if err := os.WriteFile(filepath.Join(directory, userFile), []byte(arguments[0]), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(unitPath, []byte(unit), 0o644); err != nil {
		return err
	}
	exec.Command("systemctl", "daemon-reload").Run()
	if output, err := exec.Command("systemctl", "enable", "--now", unitName).CombinedOutput(); err != nil {
		return fmt.Errorf("usługa nie ruszyła: %s", strings.TrimSpace(string(output)))
	}
	return nil
}

func copySelf(target string) error {
	own, err := os.Executable()
	if err != nil {
		return err
	}
	source, err := os.Open(own)
	if err != nil {
		return err
	}
	defer source.Close()
	copied, err := os.OpenFile(target+".new", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(copied, source)
	if err = errors.Join(err, copied.Close()); err != nil {
		return err
	}
	return os.Rename(target+".new", target)
}

func Serve(version string) error {
	stop := make(chan struct{})
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT)
	go func() { <-signals; close(stop) }()
	mark := filepath.Join(directory, markFile)
	_, err := os.Stat(mark)
	h := &host{
		directory: directory, program: program, listen: listen, controller: make(chan *Controller, 1), marked: err == nil,
		mark: func(on bool) {
			if on {
				os.WriteFile(mark, nil, 0o644)
			} else {
				os.Remove(mark)
			}
		},
		log: func(text string) {
			fmt.Println(text)
			os.WriteFile(filepath.Join(directory, failFile), []byte(text), 0o644)
		},
	}
	go func() { // systemd nie mówi usłudze o uśpieniu, więc widać je po dziurze w czasie
		controller := <-h.controller
		h.controller <- controller
		wall, steady := time.Now().Round(0), time.Now()
		for range time.Tick(time.Second) {
			if time.Now().Round(0).Sub(wall)-time.Since(steady) > 3*time.Second { // układ po wybudzeniu ma już stan z BIOS-u
				controller.Sleep()
				time.Sleep(wakePause)
				controller.Wake()
			}
			wall, steady = time.Now().Round(0), time.Now()
		}
	}()
	return h.serve(version, stop)
}

func Guard() error {
	parent := os.Getppid()
	signal.Ignore(syscall.SIGTERM, syscall.SIGINT) // systemd zamyka całą grupę naraz, a strażnik ma odejść ostatni
	return Watch(os.Stdin, os.Stdout, prepareRestore, func() {
		if os.Getppid() == parent {
			syscall.Kill(parent, syscall.SIGKILL)
			time.Sleep(200 * time.Millisecond)
		}
	})
}

func listen(serve func(readWriter)) (func(), error) {
	user, err := strconv.Atoi(content(filepath.Join(directory, userFile)))
	if err != nil {
		return nil, errors.New("nie wiadomo, dla kogo jest sterowanie. Włącz je jeszcze raz w Blackboksie")
	}
	os.Remove(socketPath)
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(os.Chmod(socketPath, 0o600), os.Chown(socketPath, user, -1)); err != nil {
		listener.Close()
		return nil, err
	}
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer connection.Close()
				connection.SetDeadline(time.Now().Add(talkLimit))
				serve(connection)
			}()
		}
	}()
	return func() { listener.Close() }, nil
}

func dial() (io.ReadWriteCloser, error) {
	connection, err := net.DialTimeout("unix", socketPath, time.Second)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) {
		return nil, ErrMissing
	}
	if err != nil {
		return nil, err
	}
	connection.SetDeadline(time.Now().Add(2 * talkLimit))
	return connection, nil
}
