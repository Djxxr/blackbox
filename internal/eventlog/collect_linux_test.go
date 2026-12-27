package eventlog

import "testing"

func TestJournalLines(t *testing.T) {
	entries := parse([]byte(`{"__REALTIME_TIMESTAMP":"1798223702000000","PRIORITY":"3","SYSLOG_IDENTIFIER":"kernel","_TRANSPORT":"kernel","MESSAGE":"mce: [Hardware Error]: CPU 1"}
{"__REALTIME_TIMESTAMP":"1798223701000000","PRIORITY":"4","_COMM":"foo","MESSAGE":"uwaga"}
{"__REALTIME_TIMESTAMP":"1798223701000000","PRIORITY":"4","_COMM":"foo","MESSAGE":[1,2,3]}
zepsuta linia`))
	if len(entries) != 2 || entries[0].Level != Error || entries[0].Source != "kernel" || entries[1].Source != "foo" || entries[1].Level != Warning {
		t.Fatalf("%+v", entries)
	}
}
