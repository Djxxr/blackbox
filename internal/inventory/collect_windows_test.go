package inventory

import "testing"

func TestTasksAreParsed(t *testing.T) {
	output := `<?xml version="1.0" encoding="UTF-16"?><Tasks>
<!-- \Folder\Kopia zapasowa -->
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task"><Settings><Enabled>false</Enabled></Settings>
<Actions Context="Author"><Exec><Command>C:\kopia.exe</Command><Arguments>/cicho</Arguments></Exec></Actions></Task>
<!-- \OneDrive-S-1 -->
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task"><Actions><ComHandler/></Actions></Task></Tasks>`
	items, err := parseTasks([]byte(output))
	if err != nil || len(items) != 2 {
		t.Fatal(items, err)
	}
	if items[0].Name != "Kopia zapasowa" || items[0].Value != `turned off: C:\kopia.exe /cicho` {
		t.Fatalf("%+v", items[0])
	}
}

func TestDiskNameIsReadable(t *testing.T) {
	if got := diskName("Disk&Ven_NVMe&Prod_Samsung_SSD_980"); got != "NVMe Samsung SSD 980" {
		t.Fatal(got)
	}
}
