package apps

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

const listed = "\r   - \r   \\ \r                                \rName                 Id                       Version     Available  Source\n" +
	"------------------------------------------------------------------------------\n" +
	"7-Zip 24.09 (x64)    7zip.7zip                24.09       25.01      winget\n" +
	"Aparat Windows       MSIX\\Microsoft.WindowsCamera_2026_x64__8wekyb3d8bbwe\n" +
	"原神 Launcher        miHoYo.GenshinImpact     1.2         \n" +
	"2 upgrades available.\n"

func TestTableIsReadByPositions(t *testing.T) {
	rows := parseTable(listed)
	if len(rows) == 0 || !slices.Equal(rows[0], []string{"7-Zip 24.09 (x64)", "7zip.7zip", "24.09", "25.01", "winget"}) {
		t.Fatalf("%q", rows)
	}
	for _, row := range rows {
		if row[0] == "2 upgrades available." {
			t.Error("a summary isn't a program")
		}
	}
	if rows := parseTable("nothing like it\n"); len(rows) != 0 {
		t.Error(rows)
	}
}

func TestWideLettersDoNotShiftColumns(t *testing.T) {
	rows := parseTable("Name       Id\n---------------------\n原神       miHoYo.Genshin\n")
	if len(rows) != 1 || rows[0][0] != "原神" || rows[0][1] != "miHoYo.Genshin" {
		t.Errorf("%q", rows)
	}
}

func TestPackageNamesCannotBeOptions(t *testing.T) {
	for _, bad := range []string{"", "-y", "--root=/", "a b", "a;b", "a\nb", "../x", "$(x)"} {
		if Proper(bad) {
			t.Errorf("%q", bad)
		}
	}
	for _, good := range []string{"7zip.7zip", "Notepad++.Notepad++", "lib32-mesa", "org.mozilla.firefox", "g++"} {
		if !Proper(good) {
			t.Errorf("%q", good)
		}
	}
	if _, err := Search("--source evil"); err == nil {
		t.Error("the searched text can't be an option")
	}
	if _, err := Parse("winget:--force"); err == nil {
		t.Error("the administrator process accepted an option")
	}
}

func TestLeftoversMatchOnlyExactNames(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Linux paths")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")
	for _, folder := range []string{".config/obs-studio", ".config/obs", ".cache/OBS Studio", ".config/microsoft", ".local/share/obs-studio-plugins"} {
		os.MkdirAll(filepath.Join(home, folder), 0o755)
	}
	os.WriteFile(filepath.Join(home, ".config/obs-studio/file"), make([]byte, 100), 0o644)
	found := remaining(Leftovers(App{Name: "OBS Studio 31.0", ID: "obs-studio", Location: "/usr"}))
	var paths []string
	for _, one := range found {
		inside, _ := filepath.Rel(home, one.Path)
		paths = append(paths, inside)
	}
	slices.Sort(paths)
	if !slices.Equal(paths, []string{".cache/OBS Studio", ".config/obs-studio"}) {
		t.Errorf("%q", paths)
	}
	if left := Leftovers(App{Name: "Microsoft", ID: "Microsoft"}); len(left) != 0 {
		t.Errorf("shared folder: %+v", left)
	}

	queue := &Queue{tasks: []Task{{Left: found}}}
	if queue.Clean([]string{filepath.Join(home, ".config/obs")}) == nil {
		t.Error("something from outside the list was deleted")
	}
	if err := queue.Clean([]string{filepath.Join(home, ".config/obs-studio")}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".local/share/Trash/files/obs-studio/file")); err != nil {
		t.Error("the file should be in the bin", err)
	}
	if left := queue.Tasks()[0].Left; len(left) != 1 {
		t.Errorf("%+v", left)
	}
}

func settle(t *testing.T, queue *Queue) []Task {
	for range 200 {
		if !queue.Busy() {
			return queue.Tasks()
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the queue stands still")
	return nil
}

func TestBatchReportsEveryProgram(t *testing.T) {
	queue := &Queue{AsAdmin: func(_ context.Context, operation Operation, apps []App, report func(int, Status, string)) error {
		if operation != Install || len(apps) != 2 {
			t.Error(operation, apps)
		}
		report(0, Working, "")
		report(0, Done, "")
		report(1, Working, "")
		report(1, Failed, "no space")
		report(7, Done, "") // a foreign number can't break anything
		return nil
	}}
	if err := queue.Start(Install, []App{{ID: "a", Source: "x"}, {ID: "b", Source: "x"}}, true); err != nil {
		t.Fatal(err)
	}
	tasks := settle(t, queue)
	if tasks[0].Status != Done || tasks[1].Status != Failed || tasks[1].Problem != "no space" {
		t.Errorf("%+v", tasks)
	}
}

func TestDeclinedConsentIsReported(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("on Windows every installer asks by itself without approval")
	}
	queue := &Queue{AsAdmin: func(context.Context, Operation, []App, func(int, Status, string)) error {
		return errors.New("without approval")
	}}
	queue.Start(Remove, []App{{ID: "a", Source: "pacman"}}, false)
	if tasks := settle(t, queue); tasks[0].Status != Failed || tasks[0].Problem != "without approval" {
		t.Errorf("%+v", tasks)
	}
	if queue.Start(Install, []App{{ID: "-y"}}, false) == nil {
		t.Error("an option instead of a name")
	}
}
