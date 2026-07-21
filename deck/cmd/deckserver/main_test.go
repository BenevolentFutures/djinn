package main

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestOfflineDeadline(t *testing.T) {
	lost := time.Date(2026, 7, 21, 12, 0, 0, 0, time.UTC)
	hold := lost.Add(1 * time.Hour)

	cases := []struct {
		name    string
		offline time.Duration
		want    time.Time
	}{
		{"disabled returns hold", 0, hold},
		{"negative treated as disabled", -1 * time.Second, hold},
		{"offline sooner than hold wins", 10 * time.Minute, lost.Add(10 * time.Minute)},
		{"hold sooner than offline wins", 2 * time.Hour, hold},
	}
	for _, c := range cases {
		if got := offlineDeadline(lost, c.offline, hold); !got.Equal(c.want) {
			t.Errorf("%s: offlineDeadline = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestDecodePowerEvent(t *testing.T) {
	cases := []struct {
		name string
		typ  uint16
		code uint16
		val  int32
		want pwrDecision
	}{
		{"KEY_POWER down arms", evKey, keyPower, 1, pwrArm},
		{"KEY_POWER up cancels", evKey, keyPower, 0, pwrCancel},
		{"autorepeat ignored", evKey, keyPower, 2, pwrIgnore},
		{"other key ignored", evKey, 114, 1, pwrIgnore},
		{"non-key event ignored", evAbs, keyPower, 1, pwrIgnore},
		{"sync event ignored", evSyn, 0, 0, pwrIgnore},
	}
	for _, c := range cases {
		if got := decodePowerEvent(c.typ, c.code, c.val); got != c.want {
			t.Errorf("%s: decodePowerEvent(%d,%d,%d) = %v, want %v", c.name, c.typ, c.code, c.val, got, c.want)
		}
	}
}

// The real hold machine, on a shrunken clock: a short press never fires, a full
// hold fires exactly once even with autorepeat noise, cancel-after-fire is safe.
func TestPwrMachine(t *testing.T) {
	const holdFor = 30 * time.Millisecond
	newM := func() (*pwrMachine, *int32) {
		var fired int32
		return &pwrMachine{holdFor: holdFor, fire: func() { atomic.AddInt32(&fired, 1) }}, &fired
	}

	m, fired := newM()
	m.feed(pwrArm)
	m.feed(pwrCancel) // released well before the threshold
	time.Sleep(3 * holdFor)
	if n := atomic.LoadInt32(fired); n != 0 {
		t.Errorf("short press fired %d times, want 0", n)
	}

	m, fired = newM()
	m.feed(pwrArm)
	m.feed(pwrIgnore) // autorepeat / unrelated events while held
	m.feed(pwrArm)    // a spurious second down must not re-arm a second timer
	time.Sleep(3 * holdFor)
	m.feed(pwrCancel) // release after the fire — must not fire again or panic
	time.Sleep(2 * holdFor)
	if n := atomic.LoadInt32(fired); n != 1 {
		t.Errorf("full hold fired %d times, want 1", n)
	}
}
