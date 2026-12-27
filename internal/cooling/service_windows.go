package cooling

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
	"time"
	"unsafe"

	"blackbox/internal/pawn"
	"blackbox/internal/service"
)

const (
	pipePath  = `\\.\pipe\BlackboxCooling`
	userValue = "User" // SID konta, które włączyło sterowanie
	markValue = "Driving"
	failure   = "Failure"

	pipeDuplex      = 3
	pipeFirst       = 0x00080000
	pipeRejectRemot = 8
	pipeInstances   = 4
	pipeConnected   = 535
	pipeBusy        = syscall.Errno(231)
	processKill     = 1
)

var (
	definition = service.Definition{
		Name: "BlackboxCooling", Title: "Blackbox Cooling", Program: "blackbox-cooling.exe", Command: CommandService, Key: `SOFTWARE\BlackboxCooling`,
		Note: "Steruje wentylatorami i pompą według krzywych z Blackboxa. Przy błędzie, uśpieniu i zamknięciu oddaje sterowanie BIOS-owi.",
	}

	kernel32       = syscall.NewLazyDLL("kernel32.dll")
	advapi32       = syscall.NewLazyDLL("advapi32.dll")
	createPipe     = kernel32.NewProc("CreateNamedPipeW")
	connectPipe    = kernel32.NewProc("ConnectNamedPipe")
	disconnectPipe = kernel32.NewProc("DisconnectNamedPipe")
	sidShape       = regexp.MustCompile(`^S-1-(5-21|12-1)(-\d{1,10}){4}$`)
)

// Status mówi, czy usługa jest i czy działa.
func Status() service.Status { return definition.Status() }

func LastFailure() string { return definition.Remembered(failure) }

// User podaje SID tego konta. Tylko ono dostanie dostęp do usługi.
func User() (string, error) {
	var token syscall.Token
	process, _ := syscall.GetCurrentProcess()
	if err := syscall.OpenProcessToken(process, syscall.TOKEN_QUERY, &token); err != nil {
		return "", err
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		return "", err
	}
	return user.User.Sid.String()
}

// Command działa jako administrator.
func Command(name string, arguments []string) error {
	definition.Forget(failure)
	err := command(name, arguments)
	if err != nil {
		definition.Remember(failure, err.Error())
	}
	return err
}

func command(name string, arguments []string) error {
	if name == CommandRemove {
		if directory, err := service.Folder(); err == nil {
			defer os.Remove(filepath.Join(directory, configName))
		}
		return definition.Remove()
	}
	if len(arguments) != 1 || !sidShape.MatchString(arguments[0]) {
		return errors.New("nie wiadomo, dla kogo jest sterowanie")
	}
	definition.Remember(userValue, arguments[0])
	definition.Forget(markValue)
	return definition.Install()
}

// Serve działa jako usługa.
func Serve(version string) error {
	directory, err := service.Folder()
	if err != nil {
		return err
	}
	program, err := os.Executable()
	if err != nil {
		return err
	}
	h := &host{
		directory: directory, program: program, listen: listen, controller: make(chan *Controller, 1),
		marked: definition.Remembered(markValue) != "",
		mark: func(on bool) {
			if on {
				definition.Remember(markValue, time.Now().Format(time.RFC3339))
			} else {
				definition.Forget(markValue)
			}
		},
		log: func(text string) { definition.Remember(failure, text) },
	}
	current := func(do func(*Controller)) {
		select {
		case controller := <-h.controller:
			h.controller <- controller
			do(controller)
		default:
		}
	}
	return service.Serve(definition, service.Events{
		Sleep: func() { current((*Controller).Sleep) },
		Wake:  func() { time.Sleep(wakePause); current((*Controller).Wake) },
	}, func(stop <-chan struct{}) error { return h.serve(version, stop) }, func(err error) { h.log(err.Error()) })
}

// Guard to proces strażnika. Rodzicem jest usługa i tylko ją wolno mu zakończyć.
func Guard() error {
	parent, err := syscall.OpenProcess(processKill|syscall.SYNCHRONIZE, false, uint32(os.Getppid()))
	if err != nil {
		return err
	}
	return Watch(os.Stdin, os.Stdout, prepareRestore, func() {
		syscall.TerminateProcess(parent, 1)
		syscall.WaitForSingleObject(parent, 2000)
	})
}

type pipe struct{ handle syscall.Handle }

func (p pipe) Read(into []byte) (int, error) {
	count, err := syscall.Read(p.handle, into)
	if err == nil && count == 0 {
		err = io.EOF
	}
	return count, err
}
func (p pipe) Write(from []byte) (int, error) { return syscall.Write(p.handle, from) }
func (p pipe) Close() error                   { return syscall.CloseHandle(p.handle) }

// listen wystawia potok, do którego ma dostęp system i jedno konto. Połączenia z sieci są odrzucane.
func listen(serve func(readWriter)) (func(), error) {
	user := definition.Remembered(userValue)
	if !sidShape.MatchString(user) {
		return nil, errors.New("nie wiadomo, dla kogo jest sterowanie. Włącz je jeszcze raz w Blackboksie")
	}
	attributes, free, err := pawn.Security("D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GRGW;;;" + user + ")")
	if err != nil {
		return nil, err
	}
	name, _ := syscall.UTF16PtrFromString(pipePath)
	open := func(first uintptr) (syscall.Handle, error) {
		handle, _, err := createPipe.Call(uintptr(unsafe.Pointer(name)), pipeDuplex|first, pipeRejectRemot, pipeInstances, mostAnswer, mostRequest, 0, uintptr(unsafe.Pointer(attributes)))
		if syscall.Handle(handle) == syscall.InvalidHandle {
			return 0, err
		}
		return syscall.Handle(handle), nil
	}
	handle, err := open(pipeFirst) // pierwszy albo wcale, więc nikt nie podstawi wcześniej własnego potoku
	if err != nil {
		free()
		return nil, fmt.Errorf("potok sterowania: %w", err)
	}
	go func() {
		for {
			if ok, _, err := connectPipe.Call(uintptr(handle), 0); ok == 0 && !errors.Is(err, syscall.Errno(pipeConnected)) {
				time.Sleep(100 * time.Millisecond)
				disconnectPipe.Call(uintptr(handle))
				continue
			}
			busy := handle
			next, err := open(0)
			for err != nil {
				time.Sleep(200 * time.Millisecond)
				next, err = open(0)
			}
			handle = next
			go func() {
				done := time.AfterFunc(talkLimit, func() { disconnectPipe.Call(uintptr(busy)) }) // milczący klient nie zajmie miejsca na zawsze
				serve(pipe{busy})
				syscall.FlushFileBuffers(busy)
				done.Stop()
				disconnectPipe.Call(uintptr(busy))
				syscall.CloseHandle(busy)
			}()
		}
	}()
	return func() {}, nil // potok znika razem z procesem usługi
}

func dial() (io.ReadWriteCloser, error) {
	name, _ := syscall.UTF16PtrFromString(pipePath)
	for deadline := time.Now().Add(time.Second); ; time.Sleep(30 * time.Millisecond) {
		const anonymous = 0x00100000 // usługa nie może działać w imieniu tego konta
		handle, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_EXISTING, anonymous, 0)
		if err == nil {
			return pipe{handle}, nil
		}
		if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
			return nil, ErrMissing
		}
		if errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
			return nil, errors.New("sterowanie włączono na innym koncie tego komputera")
		}
		if !errors.Is(err, pipeBusy) || time.Now().After(deadline) {
			return nil, err
		}
	}
}
