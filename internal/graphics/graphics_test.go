package graphics

import "testing"

func TestLoadIsCountedLikeTaskManagerDoes(t *testing.T) {
	got := loads(map[string]float64{
		"pid_10_luid_0x00000000_0x0000C3F1_phys_0_eng_0_engtype_3D":          30,
		"pid_20_luid_0x00000000_0x0000C3F1_phys_0_eng_0_engtype_3D":          45,
		"pid_20_luid_0x00000000_0x0000C3F1_phys_0_eng_4_engtype_VideoDecode": 60,
		"pid_20_luid_0x00000000_0x00001111_phys_0_eng_0_engtype_3D":          7,
		"_Total": 500,
	})
	if len(got) != 2 || got[luid(0, 0xc3f1)] != 75 || got[luid(0, 0x1111)] != 7 {
		t.Fatalf("%v", got)
	}
}

func TestTheRealCardComesFirst(t *testing.T) {
	cards := strongest([]Card{{Name: "Intel Iris Xe", Memory: 128 << 20}, {Name: "NVIDIA GeForce MX550", Memory: 2 << 30}})
	if cards[0].Name != "NVIDIA GeForce MX550" {
		t.Fatal(cards)
	}
}

func TestABigReservedBufferDoesNotMakeACardStrong(t *testing.T) {
	cards := strongest([]Card{
		{Name: "AMD Radeon(TM) Graphics", Memory: 16 << 30, Inside: Inside("AMD Radeon(TM) Graphics")},
		{Name: "NVIDIA GeForce RTX 4060", Memory: 0, Inside: Inside("NVIDIA GeForce RTX 4060")},
	})
	if cards[0].Name != "NVIDIA GeForce RTX 4060" {
		t.Fatal(cards)
	}
}

func TestInsideKnowsCardsByName(t *testing.T) {
	for name, want := range map[string]bool{
		"AMD Radeon(TM) Graphics":            true,
		"AMD Radeon Graphics":                true,
		"AMD Radeon(TM) Vega 8 Graphics":     true,
		"AMD Radeon(TM) RX Vega 11 Graphics": true,
		"AMD Radeon RX Vega 64":              false,
		"Radeon RX Vega":                     false,
		"AMD Radeon 780M Graphics":           true,
		"AMD Radeon(TM) 890M":                true,
		"AMD Radeon 8060S Graphics":          true,
		"AMD Radeon(TM) R7 Graphics":         true,
		"AMD Radeon R9 200 Series":           false,
		"AMD Radeon RX 6600":                 false,
		"AMD Radeon RX 7900 XTX":             false,
		"AMD Radeon RX 6700M":                false,
		"AMD Radeon HD 8570D":                true,
		"AMD Radeon HD 7850":                 false,
		"AMD Radeon Pro W6600":               false,
		"Intel(R) UHD Graphics 770":          true,
		"Intel(R) HD Graphics 4600":          true,
		"Intel(R) Iris(R) Xe Graphics":       true,
		"Intel(R) Iris(R) Xe MAX Graphics":   false,
		"Intel(R) Graphics":                  true,
		"Intel(R) Arc(TM) Graphics":          true,
		"Intel(R) Arc(TM) 140V GPU (16GB)":   true,
		"Intel(R) Arc(TM) A770 Graphics":     false,
		"Intel(R) Arc(TM) B580 Graphics":     false,
		"NVIDIA GeForce RTX 3060":            false,
		"NVIDIA GeForce GTX 1050 Ti":         false,
		"NVIDIA RTX A2000":                   false,
	} {
		if Inside(name) != want {
			t.Errorf("%q: %v", name, !want)
		}
	}
}

func TestTheUserCanChooseTheCard(t *testing.T) {
	before := listed
	defer func() { listed = before; Use("") }()
	listed = func() []Card { return []Card{{Name: "RTX"}, {Name: "Radeon", Inside: true}} }
	if Names()[0] != "RTX" {
		t.Fatal(Names())
	}
	Use("Radeon")
	if got := Names(); got[0] != "Radeon" || len(got) != 2 {
		t.Fatal(got)
	}
	Use("removed card")
	if Names()[0] != "RTX" {
		t.Fatal(Names())
	}
}
