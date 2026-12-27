package etw

import (
	"testing"
	"unsafe"
)

// The layout of the structures must match to the byte, because Windows writes into them itself.
func TestLayouts(t *testing.T) {
	var file logfile
	var one record
	var own properties
	for name, pair := range map[string][2]uintptr{
		"EVENT_TRACE_LOGFILEW": {unsafe.Sizeof(file), 448}, "BufferCallback": {unsafe.Offsetof(file.buffered), 400}, "EventRecordCallback": {unsafe.Offsetof(file.record), 424},
		"EVENT_RECORD": {unsafe.Sizeof(one), 112}, "TimeStamp": {unsafe.Offsetof(one.stamp), 16}, "ProviderId": {unsafe.Offsetof(one.provider), 24}, "Opcode": {unsafe.Offsetof(one.op), 45},
		"UserDataLength": {unsafe.Offsetof(one.length), 86}, "UserData": {unsafe.Offsetof(one.data), 96},
		"EVENT_TRACE_PROPERTIES": {unsafe.Sizeof(own), propertiesSize}, "EnableFlags": {unsafe.Offsetof(own.enable), 72}, "LoggerNameOffset": {unsafe.Offsetof(own.loggerName), 116},
		"ENABLE_TRACE_PARAMETERS": {unsafe.Sizeof(parameters{}), 48}, "EnableFilterDesc": {unsafe.Offsetof(parameters{}.filters), 32}, "EVENT_FILTER_DESCRIPTOR": {unsafe.Sizeof(descriptor{}), 16},
	} {
		if pair[0] != pair[1] {
			t.Errorf("%s: %d instead of %d", name, pair[0], pair[1])
		}
	}
}
