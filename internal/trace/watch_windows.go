package trace

import (
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"blackbox/internal/disks"
	"blackbox/internal/etw"
)

const (
	watchName    = "Blackbox Watch"
	watchBeat    = 15 * time.Millisecond // the ordinary pace of the Windows clock, so nothing makes it run faster
	watchUrgent  = 15                    // THREAD_PRIORITY_TIME_CRITICAL
	watchTick    = time.Second
	namesAgain   = 10 * time.Minute
	tooExpensive = 0.02 // of one core
	costAfter    = 5 * time.Minute
)

var (
	watchGUID = syscall.GUID{Data1: 0x6b1bb0c2, Data2: 0x2f5d, Data3: 0x4d6e, Data4: [8]byte{0x9a, 0x41, 0x42, 0x6c, 0x61, 0x63, 0x6b, 0x62}}
	awake     = kernel32.NewProc("QueryUnbiasedInterruptTime")
)

// Watch listens until `stop` is closed. When it turns out to cost too much on this computer, it gives up by itself.
func Watch(stop <-chan struct{}, keep func(Caught)) error {
	clock := etw.NewClock()
	w := &watcher{keep: keep}
	areas, named := drivers(), time.Now()
	decoder := &decoder{collector: w, least: time.Duration(lateDriver * float64(time.Millisecond)), areas: areas, clock: clock, disks: disks.Names(), threads: threadOwner}
	session, err := etw.Start(watchName, watchGUID, flagDPC|flagDisk, nil, func(event etw.Event) {
		if now := time.Now(); event.Provider == perfInfo && now.Sub(named) > namesAgain && len(event.Data) >= 16 {
			decoder.areas, named = drivers(), now // drivers come and go while the computer runs
		}
		decoder.add(event.Provider, event.Op, event.Ticks, event.Data)
	})
	if err != nil {
		return err
	}
	defer session.Stop()
	ended := make(chan struct{})
	defer close(ended)
	go feel(ended, w)
	began, used := time.Now(), ownTime()
	ticker := time.NewTicker(watchTick)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return nil
		case now := <-ticker.C:
			w.tick(now)
			if passed := now.Sub(began); passed >= costAfter {
				spent := ownTime()
				if float64(spent-used) > tooExpensive*float64(passed) {
					return errExpensive
				}
				began, used = now, spent
			}
		}
	}
}

// feel wakes up at an ordinary pace but before everything else. When even that is late, the whole computer stands still.
func feel(stop <-chan struct{}, w *watcher) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	thread, _, _ := kernel32.NewProc("GetCurrentThread").Call()
	kernel32.NewProc("SetThreadPriority").Call(thread, watchUrgent)
	unbiased := func() (ticks uint64) { awake.Call(uintptr(unsafe.Pointer(&ticks))); return ticks }
	last, lastAwake := time.Now(), unbiased()
	for {
		select {
		case <-stop:
			return
		default:
		}
		time.Sleep(watchBeat)
		now, nowAwake := time.Now(), unbiased()
		gap, really := now.Sub(last), time.Duration(nowAwake-lastAwake)*100 // the second one doesn't count sleep
		if late := gap - watchBeat; milliseconds(late) >= watchStall && gap < asleep && really > gap/2 {
			w.stall(Caught{At: last, Took: milliseconds(gap), Kind: Freeze})
		}
		last, lastAwake = now, nowAwake
	}
}

func ownTime() time.Duration {
	var made, ended, kernel, user syscall.Filetime
	process, _ := syscall.GetCurrentProcess()
	if syscall.GetProcessTimes(process, &made, &ended, &kernel, &user) != nil {
		return 0
	}
	ticks := func(one syscall.Filetime) int64 { return int64(one.HighDateTime)<<32 | int64(one.LowDateTime) }
	return time.Duration(ticks(kernel)+ticks(user)) * 100
}
