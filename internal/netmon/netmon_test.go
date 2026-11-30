package netmon

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

var t0 = time.Date(2026, 11, 27, 10, 0, 0, 0, time.Local)

func good(ms int) Probe {
	return Probe{OK: true, RTT: time.Duration(ms) * time.Millisecond, Sent: 2, Connected: true, GatewayOK: true}
}

func feed(m *Monitor, at *time.Time, p Probe, n int) (out []Event) {
	for i := 0; i < n; i++ {
		*at = at.Add(2 * time.Second)
		out = append(out, m.Add(*at, p)...)
	}
	return
}

func TestDownAndBack(t *testing.T) {
	m, at := New(DefaultThresholds()), t0
	if e := feed(m, &at, good(20), 5); len(e) != 0 || m.State() != Online {
		t.Fatalf("start: %v %v", e, m.State())
	}
	bad := Probe{Sent: 2, Lost: 2, Connected: true, GatewayOK: true}
	if e := feed(m, &at, bad, 2); len(e) != 0 {
		t.Fatalf("two failures must not alert: %v", e)
	}
	started := at.Add(-2 * time.Second)
	e := feed(m, &at, bad, 1)
	if len(e) != 1 || e[0].Kind != Down || !e[0].Since.Equal(started) || m.State() != Offline {
		t.Fatalf("down: %+v", e)
	}
	if e[0].Reason != "Router answers, so the internet line or provider is down." {
		t.Fatalf("reason %q", e[0].Reason)
	}
	if e := feed(m, &at, bad, 20); len(e) != 0 {
		t.Fatalf("down must alert once: %v", e)
	}
	if e := feed(m, &at, good(20), 1); len(e) != 0 {
		t.Fatalf("one good probe is not back: %v", e)
	}
	e = feed(m, &at, good(20), 1)
	if len(e) != 1 || e[0].Kind != Up || e[0].Duration != at.Sub(started) {
		t.Fatalf("up: %+v", e)
	}
	if s := m.Stats(); s.Loss != 0 {
		t.Fatalf("outage must not count as loss afterwards: %+v", s)
	}
}

func TestReasons(t *testing.T) {
	m := New(DefaultThresholds())
	if r := m.Reason(Probe{}); r != "Not connected: Wi-Fi is off or the cable is unplugged." {
		t.Fatal(r)
	}
	if r := m.Reason(Probe{Connected: true}); r != "Internet servers are not answering." {
		t.Fatal(r)
	}
	m.Add(t0, good(5))
	if r := m.Reason(Probe{Connected: true}); r != "Router not answering: check Wi-Fi or the local network." {
		t.Fatal(r)
	}
}

func TestSlowOnceThenClears(t *testing.T) {
	m, at := New(DefaultThresholds()), t0
	if e := feed(m, &at, good(350), 14); len(e) != 0 {
		t.Fatalf("needs half a window: %v", e)
	}
	e := feed(m, &at, good(350), 20)
	if len(e) != 1 || e[0].Kind != Slow || e[0].Stats.Avg != 350*time.Millisecond {
		t.Fatalf("slow: %+v", e)
	}
	e = feed(m, &at, good(20), 40)
	if len(e) != 1 || e[0].Kind != SlowCleared || m.IsSlow() {
		t.Fatalf("cleared: %+v", e)
	}
	// slow again soon after: state changes but no second warning within SlowEvery
	e = feed(m, &at, good(500), 40)
	if len(e) != 0 || !m.IsSlow() {
		t.Fatalf("repeat warning too soon: %+v", e)
	}
}

func TestPacketLoss(t *testing.T) {
	m, at := New(DefaultThresholds()), t0
	feed(m, &at, good(20), 30)
	lossy := good(20)
	lossy.Lost = 1
	e := feed(m, &at, lossy, 10)
	if len(e) != 1 || e[0].Kind != Slow || e[0].Stats.Loss < 10 {
		t.Fatalf("loss: %+v", e)
	}
}

func TestJitter(t *testing.T) {
	m, at := New(DefaultThresholds()), t0
	feed(m, &at, good(10), 1)
	feed(m, &at, good(30), 1)
	feed(m, &at, good(20), 1)
	if s := m.Stats(); s.Jitter != 15*time.Millisecond || s.Last != 20*time.Millisecond {
		t.Fatalf("%+v", s)
	}
}

func TestResumeKeepsOutage(t *testing.T) {
	m, at := New(DefaultThresholds()), t0
	feed(m, &at, Probe{Sent: 1, Lost: 1}, 3)
	m.Resume()
	if e := feed(m, &at, good(10), 2); len(e) != 1 || e[0].Kind != Up {
		t.Fatalf("%+v", e)
	}
}

func TestWeakSignal(t *testing.T) {
	m := New(DefaultThresholds())
	var n int
	for _, v := range []int{20, 20, 20, 20, 50, 20, 20, 20, 20, 20, 10, 10, 35, 10, 10, 10, 10, 10} {
		n += len(m.AddSignal(t0, v))
	}
	if n != 1 {
		t.Fatalf("want one warning, got %d", n)
	}
}

func TestUsage(t *testing.T) {
	u := &Usage{}
	if d := u.Add(t0, []Counter{{1, 1000, 500}}); d.Sum() != 0 {
		t.Fatalf("first sight counts nothing: %v", d)
	}
	if d := u.Add(t0.Add(time.Second), []Counter{{1, 3000, 900}, {2, 99, 99}}); d != (Total{2000, 400}) {
		t.Fatalf("delta %v", d)
	}
	if d := u.Add(t0.Add(2*time.Second), []Counter{{1, 100, 50}, {2, 199, 99}}); d != (Total{200, 50}) {
		t.Fatalf("restart %v", d)
	}
	path := filepath.Join(t.TempDir(), "net.json")
	if err := u.Save(path); err != nil {
		t.Fatal(err)
	}
	if err := u.Save(path); err != nil { // replacing an existing file works too
		t.Fatal(err)
	}
	u = LoadUsage(path)
	if u.Today(t0) != (Total{2200, 450}) {
		t.Fatalf("today %v", u.Today(t0))
	}
	// app closed overnight: the gap cannot be dated, so it is not counted
	next := t0.AddDate(0, 0, 1)
	if d := u.Add(next, []Counter{{1, 90000, 50}}); d.Sum() != 0 {
		t.Fatalf("stale %v", d)
	}
	u.Add(next.Add(time.Second), []Counter{{1, 90010, 60}})
	if u.LastDays(next, 7) != (Total{2210, 460}) || u.Month(next) != (Total{2210, 460}) || u.Today(next) != (Total{10, 10}) {
		t.Fatalf("sums %v %v", u.LastDays(next, 7), u.Today(next))
	}
}

func TestFormat(t *testing.T) {
	for bps, want := range map[float64]string{0: "0 kbps", 850e3: "850 kbps", 12.44e6: "12.4 Mbps", 120e6: "120 Mbps", 1.2e9: "1.20 Gbps"} {
		v, un := Rate(bps)
		if v+" "+un != want {
			t.Errorf("Rate(%v) = %s %s, want %s", bps, v, un, want)
		}
	}
	if Bytes(1536) != "2 KB" || Bytes(5<<20) != "5 MB" || Bytes(3<<29) != "1.50 GB" {
		t.Error(Bytes(1536), Bytes(5<<20), Bytes(3<<29))
	}
	if Span(45*time.Second) != "45s" || Span(200*time.Second) != "3m 20s" || Span(125*time.Minute) != "2h 05m" {
		t.Error("span")
	}
}

func TestSpeedTest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/__down" {
			n, _ := strconv.Atoi(r.URL.Query().Get("bytes"))
			_, _ = w.Write(make([]byte, min(n, 200_000)))
			return
		}
		_, _ = io.Copy(io.Discard, r.Body)
	}))
	defer srv.Close()
	s := SpeedTest{Base: srv.URL, Client: srv.Client(), DownFor: 300 * time.Millisecond, UpFor: 300 * time.Millisecond, WarmUp: 50 * time.Millisecond}
	r, err := s.Run(context.Background())
	if err != nil || r.Down <= 0 || r.Up <= 0 || r.Used == 0 {
		t.Fatalf("%+v %v", r, err)
	}
	busy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(429) }))
	defer busy.Close()
	s.Base = busy.URL
	if _, err := s.Run(context.Background()); err == nil {
		t.Fatal("a refused test must report an error")
	}
}
