package netmon

import (
	"path/filepath"
	"testing"
	"time"
)

func TestHistory(t *testing.T) {
	h := &History{}
	h.Add(Check{At: t0, Kind: CheckOK, Down: 5e6, ISP: "A"})
	h.Add(Check{At: t0.Add(time.Minute), Kind: CheckOutage})
	if _, n, down := h.Today(t0.Add(3 * time.Minute)); n != 1 || down != 2*time.Minute {
		t.Fatalf("open outage %d %v", n, down)
	}
	h.EndOutage(90 * time.Second)
	h.EndOutage(time.Hour) // nothing open: no change
	h.Add(Check{At: t0.Add(15 * time.Minute), Kind: CheckFailed})
	tests, outages, down := h.Today(t0.Add(time.Hour))
	if tests != 2 || outages != 1 || down != 90*time.Second {
		t.Fatalf("%d %d %v", tests, outages, down)
	}
	if r := h.Recent(2); len(r) != 2 || r[0].Kind != CheckFailed || r[1].Dur != 90*time.Second {
		t.Fatalf("recent %+v", r)
	}
	if c, ok := h.Latest("A"); !ok || c.Down != 5e6 {
		t.Fatalf("latest %+v %v", c, ok)
	}
	if _, ok := h.Latest("B"); ok {
		t.Fatal("another provider's speed must not be shown")
	}

	path := filepath.Join(t.TempDir(), "h.json")
	h.Add(Check{At: t0.Add(time.Hour), Kind: CheckOutage})
	if err := h.Save(path); err != nil {
		t.Fatal(err)
	}
	if err := h.Save(path); err != nil {
		t.Fatal(err)
	}
	if got := LoadHistory(path); len(got.Checks) != 4 || got.Checks[3].Dur != -1 {
		t.Fatalf("loaded %+v", got.Checks)
	}
	for i := 0; i < keepChecks+5; i++ {
		h.Add(Check{At: t0, Kind: CheckOK})
	}
	if len(h.Checks) != keepChecks {
		t.Fatal(len(h.Checks))
	}
}

func TestSlot(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 11, 27, h, m, 20, 0, time.Local) }
	clock := func(a, b time.Time) string { return a.Format("15:04") + " " + b.Format("2 15:04") }
	for _, c := range []struct {
		h, m, every int
		want        string
	}{{11, 7, 15, "11:00 27 11:15"}, {11, 45, 15, "11:45 27 12:00"}, {11, 50, 60, "11:00 27 12:00"},
		{23, 50, 15, "23:45 28 00:00"}, {23, 0, 180, "21:00 28 00:00"}, {23, 40, 50, "23:20 28 00:00"}} {
		if got := clock(Slot(at(c.h, c.m), c.every)); got != c.want {
			t.Errorf("Slot %02d:%02d every %d = %s, want %s", c.h, c.m, c.every, got, c.want)
		}
	}
}

func TestBusyProbesDoNotCountAsSlow(t *testing.T) {
	m, at := New(DefaultThresholds()), t0
	feed(m, &at, good(20), 20)
	busy := good(900)
	busy.Busy = true
	if e := feed(m, &at, busy, 30); len(e) != 0 || m.IsSlow() || m.Stats().Avg != 20*time.Millisecond {
		t.Fatalf("%+v %+v", e, m.Stats())
	}
	// an outage during a test is still noticed
	if e := feed(m, &at, Probe{Busy: true, Sent: 1, Lost: 1}, 3); len(e) != 1 || e[0].Kind != Down {
		t.Fatalf("%+v", e)
	}
}
