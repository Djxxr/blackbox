package apps

import "testing"

func TestPacman(t *testing.T) {
	apps := parsePacman("Name            : firefox\nVersion         : 146.0-1\nGroups          : None\nInstalled Size  : 274.31 MiB\n\nName            : base\nVersion         : 3-2\nInstalled Size  : 0.00 B\n")
	if len(apps) != 2 || apps[0].ID != "firefox" || apps[0].Size>>20 != 274 || apps[1].Version != "3-2" {
		t.Errorf("%+v", apps)
	}
}

func TestApt(t *testing.T) {
	updates := parseApt("Inst curl [7.88.1-10] (7.88.1-11 Debian:12 [amd64])\nInst nowy-pakiet (1.0 Debian:12 [amd64])\nConf curl (7.88.1-11 Debian:12 [amd64])\n")
	if updates["curl"] != "7.88.1-11" {
		t.Errorf("%q", updates)
	}
}

func TestRealList(t *testing.T) {
	apps, err := List()
	if err != nil {
		t.Skip(err)
	}
	t.Log(len(apps), Managers())
	for _, app := range apps {
		if app.ID == "" || app.Source == "" {
			t.Errorf("%+v", app)
		}
	}
}
