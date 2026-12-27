package disks

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"syscall"
	"unsafe"
)

const (
	queryProperty   = 0x2d1400
	lengthInfo      = 0x700a0 // IOCTL_DISK_GET_DRIVE_GEOMETRY_EX
	propertyDevice  = 0
	propertySeek    = 7
	propertyAdapter = 49
	propertyNVMe    = 50 // StorageDeviceProtocolSpecificProperty
	busNVMe         = 17
	busUSB          = 7
	mostDrives      = 16
	healthLog       = 512
	protocolNVMe    = 3
	logPage         = 2
	pageHealth      = 2
	queryHeader     = 8
	protocolLength  = 40
)

func ask(handle syscall.Handle, code uint32, question, answer []byte) (int, error) {
	var size uint32
	var from *byte
	if len(question) > 0 {
		from = &question[0]
	}
	err := syscall.DeviceIoControl(handle, code, from, uint32(len(question)), &answer[0], uint32(len(answer)), &size, nil)
	return int(size), err
}

const adminAccess = syscall.GENERIC_READ | syscall.GENERIC_WRITE // Windows requires this much to ask a SATA disk about SMART

// Read reads what the account may see. A standard one gets a handle without rights to data, and with it only NVMe disks.
func Read() ([]Health, error) {
	if elevated() {
		return read(adminAccess)
	}
	return read(0)
}

func elevated() bool {
	token, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		return false
	}
	defer token.Close()
	const tokenElevation = 20
	var on, size uint32
	err = syscall.GetTokenInformation(token, tokenElevation, (*byte)(unsafe.Pointer(&on)), 4, &size)
	return err == nil && on != 0
}

// ReadAsAdmin reads SATA disks too. It runs only in Deep scan and in the Sensors service. It sends only SMART read commands.
func ReadAsAdmin() ([]Health, error) { return read(adminAccess) }

func read(access uint32) ([]Health, error) {
	disks := []Health{}
	var failure error
	for number := range mostDrives {
		path, _ := syscall.UTF16PtrFromString(fmt.Sprintf(`\\.\PhysicalDrive%d`, number))
		handle, err := syscall.CreateFile(path, access, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
		if err != nil && access != 0 { // another program may hold the disk exclusively, but the name is visible anyway
			handle, err = syscall.CreateFile(path, 0, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
		}
		if err != nil {
			continue
		}
		disk, bus := describe(handle)
		if disk.Name != "" && bus != busUSB {
			if bus == busNVMe {
				if err := nvme(handle, &disk); err != nil {
					disk.Reason = reason(err)
					failure = errors.Join(failure, fmt.Errorf("%s: %w", disk.Name, err))
				}
			} else if access != 0 {
				if err := sata(handle, &disk); err != nil {
					disk.Reason = reason(err)
					failure = errors.Join(failure, fmt.Errorf("%s: %w", disk.Name, err))
				}
			} else {
				failure = errors.Join(failure, fmt.Errorf("%s: %w", disk.Name, errNoAccess))
			}
			disks = append(disks, disk)
		}
		syscall.CloseHandle(handle)
	}
	return disks, failure
}

func reason(err error) string {
	if errors.Is(err, errNoAccess) {
		return ""
	}
	return err.Error()
}

// Names joins the disk number in Windows with its name.
func Names() map[uint32]string {
	names := map[uint32]string{}
	for number := range mostDrives {
		path, _ := syscall.UTF16PtrFromString(fmt.Sprintf(`\\.\PhysicalDrive%d`, number))
		handle, err := syscall.CreateFile(path, 0, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
		if err != nil {
			continue
		}
		if disk, _ := describe(handle); disk.Name != "" {
			names[uint32(number)] = disk.Name
		}
		syscall.CloseHandle(handle)
	}
	return names
}

func describe(handle syscall.Handle) (Health, uint32) {
	question := make([]byte, 12)
	answer := make([]byte, 1024)
	size, err := ask(handle, queryProperty, question, answer)
	if err != nil || size < 36 {
		return Health{}, 0
	}
	text := func(at int) string {
		offset := int(binary.LittleEndian.Uint32(answer[at:]))
		if offset == 0 || offset >= size {
			return ""
		}
		end := offset
		for end < size && answer[end] != 0 {
			end++
		}
		return strings.TrimSpace(string(answer[offset:end]))
	}
	disk := Health{Name: strings.TrimSpace(text(12) + " " + text(16)), Kind: "HDD"}
	bus := binary.LittleEndian.Uint32(answer[28:])
	binary.LittleEndian.PutUint32(question, propertySeek)
	if size, err := ask(handle, queryProperty, question, answer); err == nil && size >= 9 && answer[8] == 0 {
		disk.Kind = "SSD"
	}
	if bus == busNVMe {
		disk.Kind = "NVMe"
	}
	if size, err := ask(handle, lengthInfo, nil, answer); err == nil && size >= 32 {
		disk.Size = int64(binary.LittleEndian.Uint64(answer[24:]))
	}
	return disk, bus
}

// nvme asks in several ways, because disk drivers understand the same question differently.
func nvme(handle syscall.Handle, disk *Health) (err error) {
	for _, property := range []uint32{propertyNVMe, propertyAdapter} {
		for _, space := range []uint32{0, 0xffffffff} {
			if err = askNVMe(handle, property, space, disk); err == nil || errors.Is(err, errNoAccess) {
				return err
			}
		}
	}
	return fmt.Errorf("this disk's driver doesn't report health: %w", err)
}

func askNVMe(handle syscall.Handle, property, space uint32, disk *Health) error {
	buffer := make([]byte, queryHeader+protocolLength+healthLog)
	put := func(at int, value uint32) { binary.LittleEndian.PutUint32(buffer[at:], value) }
	put(0, property)
	put(queryHeader, protocolNVMe)
	put(queryHeader+4, logPage)
	put(queryHeader+8, pageHealth)
	put(queryHeader+12, space)
	put(queryHeader+16, protocolLength)
	put(queryHeader+20, healthLog)
	size, err := ask(handle, queryProperty, buffer, buffer)
	if errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
		return errNoAccess
	}
	if err != nil {
		return err
	}
	if size < len(buffer) {
		return errors.New("incomplete response from the disk")
	}
	parseHealth(buffer[queryHeader+protocolLength:], disk)
	return nil
}

const (
	receiveSmart = 0x7c088 // SMART_RCV_DRIVE_DATA
	smartHeader  = 32
	smartAnswer  = 16
	smartValues  = 0xd0
	smartLimits  = 0xd1
	smartCommand = 0xb0
	smartPage    = 512
	smartTable   = 362     // the attributes take this much of the page
	passThrough  = 0x4d02c // IOCTL_ATA_PASS_THROUGH
)

// sata asks in two ways. The Windows driver knows the first, and some Intel and AMD drivers the second as well.
func sata(handle syscall.Handle, disk *Health) error {
	var failures error
	for _, way := range []func(syscall.Handle, byte) ([]byte, error){smartReceive, smartThrough} {
		values, err := way(handle, smartValues)
		if err == nil && empty(values) {
			err = errors.New("empty response from the disk")
		}
		if err != nil {
			failures = errors.Join(failures, err)
			continue
		}
		limits, _ := way(handle, smartLimits)
		parseSmart(values, limits, disk)
		return nil
	}
	return fmt.Errorf("the disk didn't return SMART: %s", strings.ReplaceAll(failures.Error(), "\n", "; "))
}

func empty(content []byte) bool {
	for _, one := range content {
		if one != 0 {
			return false
		}
	}
	return true
}

func smartReceive(handle syscall.Handle, feature byte) ([]byte, error) {
	question := make([]byte, smartHeader+1)
	binary.LittleEndian.PutUint32(question, smartPage)
	copy(question[4:], []byte{feature, 1, 1, 0x4f, 0xc2, 0xa0, smartCommand})
	answer := make([]byte, smartAnswer+smartPage)
	size, err := ask(handle, receiveSmart, question, answer)
	if err == nil && size < smartAnswer+smartTable {
		err = errors.New("incomplete response from the disk")
	}
	return answer[smartAnswer:], err
}

// smartThrough sends the same read command through ATA PASS THROUGH (the ATA_PASS_THROUGH_EX structure for 64 bits).
func smartThrough(handle syscall.Handle, feature byte) ([]byte, error) {
	const header, ready, dataIn, seconds, failed = 48, 1, 2, 5, 1
	buffer := make([]byte, header+smartPage)
	binary.LittleEndian.PutUint16(buffer, header)
	binary.LittleEndian.PutUint16(buffer[2:], ready|dataIn)
	binary.LittleEndian.PutUint32(buffer[8:], smartPage)
	binary.LittleEndian.PutUint32(buffer[12:], seconds)
	binary.LittleEndian.PutUint64(buffer[24:], header)
	copy(buffer[40:], []byte{feature, 1, 1, 0x4f, 0xc2, 0xa0, smartCommand})
	size, err := ask(handle, passThrough, buffer, buffer)
	if err == nil && (size < header+smartTable || buffer[46]&failed != 0) {
		err = errors.New("the disk rejected the command")
	}
	return buffer[header:], err
}
