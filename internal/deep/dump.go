package deep

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
)

// Dump is a summary of one minidump after a Blue Screen.
type Dump struct {
	File   string    `json:"file"`
	Time   time.Time `json:"time"`
	Code   string    `json:"code"`
	Params []string  `json:"params"`
	// Module is the driver whose code holds the address of the error. Empty when the file doesn't allow it.
	Module string `json:"module"`
	// Kernel says that this is part of Windows itself, and such an address doesn't point to the culprit.
	Kernel bool `json:"kernel"`
	// Stack is the drivers from outside Windows whose addresses are on the stack, from the nearest. They were working just before the error, but that isn't guilt yet.
	Stack []string `json:"stack"`
}

// Where the fields are in a 64-bit Windows kernel dump.
const (
	dumpSignature  = "PAGEDU64"
	atCode         = 0x38
	atParams       = 0x40
	atTime         = 0xfa8
	atTriage       = 0x2000
	triageStack    = atTriage + 0x28
	triageStacked  = atTriage + 0x2c
	mostStack      = 64 << 10
	mostOnStack    = 6
	triageDrivers  = atTriage + 0x30
	triageCount    = atTriage + 0x34
	entryModule    = 0x08 // the position of the module's name stands before its description
	moduleBase     = entryModule + 0x30
	moduleSize     = entryModule + 0x40
	kernelSpace    = 0xffff800000000000
	mostDrivers    = 2000
	largestModule  = 512 << 20
	filetimeToUnix = 116444736000000000
)

// Which parameter of the stop code is the address of the error. Other codes give no address or something else.
var faultParameter = map[uint32]int{
	0x0a: 3, 0xd1: 3, 0x1e: 1, 0x3b: 1, 0x50: 2, 0x7e: 1, 0x8e: 1, 0x1000007e: 1, 0x1000008e: 1,
}

var windowsModules = []string{"ntoskrnl.exe", "ntkrnlmp.exe", "hal.dll", "win32k.sys", "win32kbase.sys", "win32kfull.sys", "ntfs.sys", "fltmgr.sys", "tcpip.sys", "ndis.sys", "dxgkrnl.sys", "dxgmms2.sys", "dxgmms1.sys", "storport.sys", "stornvme.sys", "storahci.sys", "classpnp.sys", "disk.sys", "partmgr.sys", "volmgr.sys", "volsnap.sys", "wdf01000.sys", "acpi.sys", "pci.sys", "usbxhci.sys", "usbhub3.sys", "afd.sys", "netio.sys", "fwpkclnt.sys", "watchdog.sys", "kdcom.dll", "intelppm.sys", "amdppm.sys", "processr.sys", "http.sys", "srv2.sys", "mup.sys", "rdbss.sys", "luafv.sys", "filecrypt.sys", "wcifs.sys", "cldflt.sys", "bam.sys", "ci.dll", "cng.sys"}

type module struct {
	name       string
	base, size uint64
}

func parseDump(name string, data []byte) (Dump, error) {
	if len(data) < atTriage || string(data[:8]) != dumpSignature {
		return Dump{}, errors.New("this isn't a 64-bit Windows dump")
	}
	code := binary.LittleEndian.Uint32(data[atCode:])
	dump := Dump{File: name, Code: fmt.Sprintf("0x%x", code), Params: []string{}, Stack: []string{}}
	if ticks := int64(binary.LittleEndian.Uint64(data[atTime:])); ticks > filetimeToUnix {
		dump.Time = time.Unix(0, (ticks-filetimeToUnix)*100)
	}
	var params [4]uint64
	for i := range params {
		params[i] = binary.LittleEndian.Uint64(data[atParams+8*i:])
		dump.Params = append(dump.Params, fmt.Sprintf("0x%x", params[i]))
	}
	modules := modulesOf(data)
	dump.Stack = stackOf(data, modules)
	index, known := faultParameter[code]
	if !known {
		return dump, nil
	}
	for _, module := range modules {
		if address := params[index]; address >= module.base && address < module.base+module.size {
			dump.Module = module.name
			dump.Kernel = Windows(module.name)
		}
	}
	return dump, nil
}

// Windows says whether this is a file of Windows itself. Almost every error goes through those, so they prove nothing.
func Windows(name string) bool {
	return slices.ContainsFunc(windowsModules, func(own string) bool { return strings.EqualFold(own, name) })
}

// stackOf looks on the stack for addresses that lie in the code of drivers from outside Windows.
func stackOf(data []byte, modules []module) []string {
	found := []string{}
	start, size := int(binary.LittleEndian.Uint32(data[triageStack:])), int(binary.LittleEndian.Uint32(data[triageStacked:]))
	if start < atTriage || size <= 0 || size > mostStack || start+size > len(data) {
		return found
	}
	for at := start; at+8 <= start+size && len(found) < mostOnStack; at += 8 {
		address := binary.LittleEndian.Uint64(data[at:])
		if address < kernelSpace {
			continue
		}
		for _, module := range modules {
			if address >= module.base && address < module.base+module.size && !Windows(module.name) && !slices.Contains(found, module.name) {
				found = append(found, module.name)
			}
		}
	}
	return found
}

// modulesOf reads the list of drivers. The size of one entry depends on the version of Windows and isn't
// written anywhere, so only the one with which every entry has a sensible name, address and size fits.
// If none fits, the list is empty: better not to know than to point to the wrong driver.
func modulesOf(data []byte) []module {
	if len(data) < triageCount+4 {
		return nil
	}
	start := int(binary.LittleEndian.Uint32(data[triageDrivers:]))
	count := int(binary.LittleEndian.Uint32(data[triageCount:]))
	if count == 0 || count > mostDrivers || start < atTriage || start >= len(data) {
		return nil
	}
	for size := 0x80; size <= 0x120; size += 8 {
		modules := make([]module, 0, count)
		for i := range count {
			at := start + i*size
			if at+moduleSize+4 > len(data) {
				break
			}
			found := module{
				name: dumpText(data, int(binary.LittleEndian.Uint32(data[at:]))),
				base: binary.LittleEndian.Uint64(data[at+moduleBase:]),
				size: uint64(binary.LittleEndian.Uint32(data[at+moduleSize:])),
			}
			if found.name == "" || found.base < kernelSpace || found.base%0x1000 != 0 || found.size == 0 || found.size > largestModule {
				break
			}
			modules = append(modules, found)
		}
		if len(modules) == count {
			return modules
		}
	}
	return nil
}

// dumpText reads a file name: length in characters, then UTF-16. It returns empty text when it doesn't look like a name.
func dumpText(data []byte, at int) string {
	if at < atTriage || at+4 > len(data) {
		return ""
	}
	length := int(binary.LittleEndian.Uint32(data[at:]))
	if name := dumpName(data, at, length); name != "" {
		return name
	}
	return dumpName(data, at, length/2) // some versions give the length in bytes
}

func dumpName(data []byte, at, length int) string {
	if length < 3 || length > 260 || at+4+2*length > len(data) {
		return ""
	}
	wide := make([]uint16, length)
	for i := range wide {
		wide[i] = binary.LittleEndian.Uint16(data[at+4+2*i:])
		if wide[i] < 0x20 || wide[i] == 0x7f || wide[i] > 0x2ff {
			return ""
		}
	}
	name := string(utf16.Decode(wide))
	name = name[strings.LastIndexByte(name, '\\')+1:]
	if !strings.Contains(name, ".") {
		return ""
	}
	return name
}
