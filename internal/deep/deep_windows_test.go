package deep

import "testing"

func TestOneDiskAndManyDisksAreRead(t *testing.T) {
	one, err := parseDisks([]byte("\xef\xbb\xbf" + `{"Name":"Samsung SSD 980 ","Media":"SSD","Status":"Healthy","Wear":3,"Temperature":41,"Hours":5120,"Read":0,"Write":null}`))
	if err != nil || len(one) != 1 || one[0].Name != "Samsung SSD 980" || *one[0].Wear != 3 || *one[0].Errors != 0 || one[0].Worrying() {
		t.Fatalf("%+v %v", one, err)
	}
	many, err := parseDisks([]byte(`[{"Name":"A","Status":"Healthy","Wear":null,"Temperature":0,"Hours":null,"Read":null,"Write":null},{"Name":"B","Status":"Warning"}]`))
	if err != nil || len(many) != 2 || many[0].Wear != nil || many[0].Temperature != nil || many[0].Errors != nil || !many[1].Worrying() {
		t.Fatalf("%+v %v", many, err)
	}
	if _, err := parseDisks(nil); err == nil {
		t.Fatal("an empty answer isn't a healthy disk")
	}
}
