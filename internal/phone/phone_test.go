package phone

import (
	"strings"
	"testing"
	"time"
)

// The answers below follow the code of Android that prints them (ApplicationExitInfo, DropBoxManagerService, BatteryService, BatteryStats).
var answers = map[string]string{
	"properties": "[persist.sys.timezone]: [Europe/Warsaw]\n[ro.build.version.release]: [15]\n[ro.build.version.security_patch]: [2025-08-05]\n[ro.product.manufacturer]: [samsung]\n[ro.product.model]: [SM-S911B]\n[sys.boot.reason]: [kernel_panic,null]\n",
	"battery": `Current Battery Service state:
  AC powered: false
  USB powered: true
  Charge counter: 2750000
  status: 2
  health: 2
  present: true
  level: 81
  scale: 100
  voltage: 4123
  temperature: 287
  technology: Li-ion
`,
	"capacity": "  Estimated battery capacity: 3785 mAh\n  Last learned battery capacity: 2914 mAh\n  Min learned battery capacity: 2890 mAh\n",
	"heat":     "IsStatusOverride: false\nThermalEventListeners:\nThermal Status: 0\n",
	"space":    "Filesystem       1K-blocks      Used Available Use% Mounted on\n/dev/block/dm-50 233000000 219000000  14000000  94% /data\n",
	"uptime":   "186432.12 700000.11\n",
	"exits": `ACTIVITY MANAGER PROCESS EXIT INFO (dumpsys activity exit-info)
Last Timestamp of Persistence Into Persistent Storage: 2026-12-26 20:10:11.100
  package: com.example.maps
    Historical Process Exit for uid=10231
        ApplicationExitInfo #0:
          timestamp=2026-12-26 19:02:12.345 pid=2311 realUid=10231 packageUid=10231 definingUid=10231 user=0
          process=com.example.maps reason=4 (APP CRASH(EXCEPTION)) subreason=0 (UNKNOWN) status=0
          importance=100 pss=120MB rss=210MB description=crash state=empty trace=null
        ApplicationExitInfo #1:
          timestamp=2026-12-25 08:00:00.000 pid=1 realUid=10231 packageUid=10231 definingUid=10231 user=0
          process=com.example.maps:remote reason=6 (ANR) subreason=0 (UNKNOWN) status=0
          importance=100 pss=0.00 rss=0.00 description=user request after error: Input dispatching timed out state=empty trace=/data/system/x.gz
        ApplicationExitInfo #2:
          timestamp=2026-12-25 07:00:00.000 pid=9 realUid=10231 packageUid=10231 definingUid=10231 user=0
          process=com.example.maps reason=3 (LOW_MEMORY) subreason=0 (UNKNOWN) status=0
          importance=400 pss=0.00 rss=0.00 description=null state=empty trace=null
        ApplicationExitInfo #3:
          timestamp=2026-12-25 06:00:00.000 pid=9 realUid=10231 packageUid=10231 definingUid=10231 user=0
          process=com.example.maps reason=10 (USER REQUESTED) subreason=0 (UNKNOWN) status=0
          importance=400 pss=0.00 rss=0.00 description=stop com.example.maps state=empty trace=null
`,
	"crashes": `Drop box contents: 214 entries
Max entries: 1000
Low priority rate limit period: 2000 ms
Searching for: data_app_crash

========================================
2026-12-24 21:00:00 data_app_crash (text, 812 bytes)
Process: com.example.maps
PID: 991
Package: com.example.maps v1201 (12.0.1)
Foreground: Yes
Build: samsung/dm1q/dm1q:15/x:user/release-keys

java.lang.OutOfMemoryError: Failed to allocate a 65552 byte allocation
	at com.example.maps.Tile.load(Tile.java:88)
	at android.os.Handler.dispatchMessage(Handler.java:106)

========================================
2026-12-26 19:02:11 data_app_crash (text, 912 bytes)
Process: com.example.maps
Package: com.example.maps v1210 (12.1.0)
Foreground: Yes

java.lang.IllegalStateException: Map is closed
	at com.example.maps.Map.draw(Map.java:12)
`,
	"stuck": "Searching for: data_app_anr\n\n(No entries found.)\n",
}

func TestPhoneReport(t *testing.T) {
	now := time.Date(2026, 12, 27, 19, 0, 0, 0, time.UTC)
	report := understand(answers, now)
	if report.Name != "Samsung SM-S911B" || report.Android != "15" || report.Uptime != 186432 || report.Free != 14_000_000<<10 || report.Hot != 0 || report.Killed != 1 {
		t.Errorf("%+v", report)
	}
	if b := report.Battery; b.Level != 81 || b.Temperature != 28.7 || b.Voltage != 4.123 || b.Health != "good" || b.Designed != 3785 || b.Learned != 2914 {
		t.Errorf("%+v", b)
	}
	if len(report.Troubles) != 2 {
		t.Fatalf("%+v", report.Troubles)
	}
	crash, stuck := report.Troubles[0], report.Troubles[1]
	if crash.Count != 2 || crash.Version != "12.1.0" || crash.Reason != "java.lang.IllegalStateException: Map is closed" || len(crash.Lines) != 2 { // one crash is in two places, but it's one crash
		t.Errorf("%+v", crash)
	}
	if stuck.Kind != "stuck" || stuck.App != "com.example.maps" || !strings.Contains(stuck.Reason, "timed out") || stuck.Step == "" {
		t.Errorf("%+v", stuck)
	}
	tones := map[string]int{}
	for _, finding := range report.Findings {
		tones[finding.Tone]++
	}
	if tones["warn"] != 3 || tones["bad"] != 1 { // battery at 76%, 6% free, an old patch; a kernel panic
		t.Errorf("%+v", report.Findings)
	}
}

func TestSilentPhoneIsNotHealthy(t *testing.T) {
	report := understand(map[string]string{"properties": "[ro.product.model]: [X]\n"}, time.Now())
	if len(report.Silent) != 2 || len(report.Findings) != 0 || report.Battery.Level != -1 || report.Hot != -1 {
		t.Errorf("%+v", report)
	}
}

func TestPhonesOnTheList(t *testing.T) {
	phones := parsePhones("* daemon started successfully\nList of devices attached\n" +
		"R5CT1234ABC            device usb:1-2 product:dm1qxx model:SM_S911B device:dm1q transport_id:1\n" +
		"0A111FDD4000AB         unauthorized usb:1-3 transport_id:2\n" +
		"no-such\n; rm -rf x device\n" +
		"FA79J1A0                no permissions (missing udev rules?); see [http://developer.android.com/tools/device.html] usb:1-4\n")
	if len(phones) != 3 || phones[0].Model != "SM S911B" || phones[0].State != "ready" || phones[1].State != "ask" || phones[2].State != "blocked" {
		t.Errorf("%+v", phones)
	}
}

// Every question only reads. A new one has to be added here on purpose.
func TestQuestionsOnlyRead(t *testing.T) {
	for name, question := range questions {
		text := strings.Join(question, " ")
		if question[0] != "getprop" && question[0] != "dumpsys" && question[0] != "df" && question[0] != "cat" || strings.ContainsAny(text, ";|&><$`") {
			t.Errorf("%s: %s", name, text)
		}
		for _, word := range []string{"set", "reset", "unplug", "--reset", "--write", "-f", "clear"} {
			for _, part := range question[1:] {
				if part == word {
					t.Errorf("%s changes something: %s", name, text)
				}
			}
		}
	}
}
