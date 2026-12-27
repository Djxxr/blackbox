package maintain

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestEveryJobExplainsItselfAndUsesFullPath(t *testing.T) {
	seen := map[string]bool{}
	for _, job := range Jobs() {
		if job.Title == "" || job.Note == "" || job.Took == "" || job.Tool == "" || seen[job.ID] {
			t.Errorf("%+v", job)
		}
		if !filepath.IsAbs(job.program) {
			t.Errorf("%s: %s", job.ID, job.program)
		}
		seen[job.ID] = true
	}
	if _, found := Find("format"); found {
		t.Error("nieznane zadanie")
	}
}

func TestTailSkipsProgress(t *testing.T) {
	text := "Verification 10% complete.\rVerification 100% complete.\r\n\r\nWindows Resource Protection did not find any integrity violations.\r\n"
	if got := tail(text); got != "Windows Resource Protection did not find any integrity violations." {
		t.Errorf("%q", got)
	}
	if got := lastPercent([]byte("[==== 12.5% ] \r [===== 45,8 %")); got != 45 {
		t.Error(got)
	}
	if lastPercent([]byte("nic")) != -1 {
		t.Error("postęp z niczego")
	}
}

func TestRunReportsFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("powłoka z Linuksa")
	}
	job := Job{ID: "x", program: "/bin/sh", arguments: []string{"-c", "echo pierwsza; echo druga >&2; exit 3"},
		verdict: func(code int, text string) string { return strings.Repeat("!", code) + text[:3] }}
	if result := job.Run(func(int) {}); result.OK || result.Verdict != "!!!pie" || result.Output != "pierwsza\ndruga" {
		t.Errorf("%+v", result)
	}
	job.program = "/nie/ma"
	if result := job.Run(func(int) {}); result.OK || result.Verdict == "" {
		t.Errorf("%+v", result)
	}
}
