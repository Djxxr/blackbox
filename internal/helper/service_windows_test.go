package helper

import (
	"os"
	"testing"
	"time"

	"blackbox/internal/sensors"
)

// Prawdziwa pamięć współdzielona i prawdziwy brak sterownika. Usługa ma wtedy powiedzieć, co jest nie tak.
func TestPublishingWithoutDriver(t *testing.T) {
	if driverVersion() != "" {
		t.Skip("na tym komputerze jest sterownik")
	}
	stop, done := make(chan struct{}), make(chan error)
	go func() { done <- publish("test", stop) }()
	var shared sensors.Shared
	for range 100 {
		if found, ok := sensors.ReadShared(); ok && found.Problem != "" {
			shared = found
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	close(stop)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if shared.Problem == "" || shared.Version != "test" || len(shared.Readings) != 0 {
		t.Errorf("%+v", shared)
	}
	if definition.Remembered(guardValue) != "" {
		t.Error("bez odczytu nie ma czego pilnować")
	}
	t.Logf("%+v %+v", shared, Identify())
}

// Pełna droga usługi. Zmienia system, więc działa tylko na wyraźne życzenie, np. w Wine.
func TestServiceLifecycle(t *testing.T) {
	if os.Getenv("BLACKBOX_TEST_SERVICE") == "" {
		t.Skip("ustaw BLACKBOX_TEST_SERVICE=1")
	}
	definition.Remember(guardValue, "wcześniej")
	if definition.Remembered(guardValue) == "" {
		t.Fatal("wpis nie przetrwał")
	}
	definition.Forget(guardValue)
	t.Log(definition.Install(), Status(definition.Status())) // plik testu nie umie być usługą, więc samo uruchomienie się nie uda
	if Status(definition.Status()) == Missing {
		t.Error("usługi nie ma na liście")
	}
	if err := definition.Remove(); err != nil {
		t.Error(err)
	}
}
