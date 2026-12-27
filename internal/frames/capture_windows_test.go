package frames

import (
	"encoding/binary"
	"testing"
	"time"

	"blackbox/internal/etw"
)

func TestStreamsAreKeptApart(t *testing.T) {
	names := map[uint32]string{1: "game.exe", 2: "vulkan.exe", 3: "dwm.exe"}
	c := &counter{streams: map[key]*stream{}, name: func(id uint32) string { return names[id] }}
	clock := etw.Clock{Rate: 1000, Start: time.Now()}
	present := func(chain uint64, flags uint32) []byte {
		data := make([]byte, 16)
		binary.LittleEndian.PutUint64(data, chain)
		binary.LittleEndian.PutUint32(data[8:], flags)
		return data
	}
	for i := range int64(1000) {
		c.hear(etw.Event{Provider: dxgi, Process: 1, Ticks: i * 10, Data: present(7, 0)})
		c.hear(etw.Event{Provider: dxgi, Process: 1, Ticks: i*10 + 1, Data: present(7, presentTest)})
		c.hear(etw.Event{Provider: kernel, Process: 1, Ticks: i * 5})
		c.hear(etw.Event{Provider: kernel, Process: 2, Ticks: i * 20})
		c.hear(etw.Event{Provider: dxgi, Process: 3, Ticks: i * 10, Data: present(9, 0)})
		if i%4 == 0 { // a small helper window of the same game
			c.hear(etw.Event{Provider: dxgi, Process: 1, Ticks: i * 10, Data: present(8, 0)})
		}
	}
	if early := c.take(false, clock); len(early) != 0 {
		t.Error("the game is still running")
	}
	got := map[string]float64{}
	for _, session := range c.take(true, clock) {
		got[session.Game] = session.Average
	}
	if len(got) != 2 || got["game.exe"] < 99 || got["game.exe"] > 101 || got["vulkan.exe"] < 49 || got["vulkan.exe"] > 51 {
		t.Error(got)
	}
	if len(c.streams) != 0 {
		t.Error("finished games stayed in memory")
	}
}
