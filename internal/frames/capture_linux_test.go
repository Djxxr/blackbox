package frames

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestMangoHudLog(t *testing.T) {
	var log strings.Builder
	log.WriteString("os,cpu,gpu,ram,kernel,driver,cpuscheduler\nArch,Ryzen,GTX,32,6.12,550,\nfps,frametime,cpu_load,gpu_load\n")
	for range 700 {
		fmt.Fprintf(&log, "60.0,16.667,20,90\n")
	}
	ended := time.Now()
	session := parseLog(strings.NewReader(log.String()), "cs2", ended)
	if session == nil || session.Frames != 700 || session.Average < 59.9 || session.Average > 60.1 || session.To != ended.UnixMilli() || session.Source != "MangoHud" {
		t.Fatalf("%+v", session)
	}
	if parseLog(strings.NewReader("a,b\n1,2\n"), "x", ended) != nil {
		t.Error("obcy plik udaje log")
	}
	if outputFolder("fps\noutput_folder=/home/ja/logi\n") != "/home/ja/logi" {
		t.Error("folder z settings")
	}
}
