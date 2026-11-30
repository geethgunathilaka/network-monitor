// Package netmon holds the network logic of the meter: connection quality (up, down,
// slow, weak Wi-Fi), data usage totals and the speed test. It has no Windows code, so
// it can be tested anywhere; the caller feeds it probe results and byte counters.
package netmon

import (
	"time"
)

// Probe is the result of one connectivity check.
type Probe struct {
	OK        bool          // the internet answered
	RTT       time.Duration // best round trip, when OK
	Sent      int           // echo requests that count towards packet loss
	Lost      int           // how many of those got no answer
	Connected bool          // the PC has a network connection at all
	GatewayOK bool          // the router answered
	// GatewayRTT is the round trip to the router, when it answered.
	GatewayRTT time.Duration
	// Busy marks a probe taken during a speed test: it still shows whether the line is
	// up, but says nothing about how fast it normally is.
	Busy bool
}

// Thresholds decide when to warn.
type Thresholds struct {
	DownAfter  int           // failed probes in a row before "down"
	UpAfter    int           // good probes in a row before "back"
	Window     int           // probes used for latency, jitter and loss
	SlowRTT    time.Duration // average latency that counts as slow
	SlowLoss   float64       // packet loss percent that counts as slow
	WeakSignal int           // Wi-Fi signal percent that counts as weak
	SlowEvery  time.Duration // shortest time between two "slow" warnings
}

// DefaultThresholds suit a probe every 2 seconds.
func DefaultThresholds() Thresholds {
	return Thresholds{DownAfter: 3, UpAfter: 2, Window: 30, SlowRTT: 200 * time.Millisecond, SlowLoss: 10,
		WeakSignal: 30, SlowEvery: 10 * time.Minute}
}

// State is whether the internet is reachable.
type State int

const (
	Checking State = iota
	Online
	Offline
)

// Kind is what happened.
type Kind int

const (
	Down Kind = iota
	Up
	Slow
	SlowCleared
	WeakSignal
)

// Event is something worth telling the user.
type Event struct {
	Kind     Kind
	At       time.Time
	Since    time.Time     // Down and Up: when the outage began
	Duration time.Duration // Up: how long it lasted
	Reason   string        // Down: the most likely cause
	Stats    Stats         // Slow
	Signal   int           // WeakSignal
}

// Stats summarises the recent probes.
type Stats struct {
	Last   time.Duration // latest successful round trip
	Avg    time.Duration
	Jitter time.Duration // average change between successive round trips
	Loss   float64       // percent
	Count  int           // probes in the window
}

// Monitor turns probe results into state changes. It is not safe for concurrent use.
type Monitor struct {
	T Thresholds

	state       State
	fails, oks  int
	failedSince time.Time
	downSince   time.Time
	gatewaySeen bool
	window      []Probe

	slow       bool
	lastSlowAt time.Time

	weakCount int
	weak      bool
}

// New returns a monitor with the given thresholds.
func New(t Thresholds) *Monitor { return &Monitor{T: t} }

// State returns whether the internet is currently reachable.
func (m *Monitor) State() State { return m.state }

// IsSlow reports whether the connection is currently considered slow.
func (m *Monitor) IsSlow() bool { return m.slow }

// DownSince is when the current outage began (zero when not offline).
func (m *Monitor) DownSince() time.Time {
	if m.state != Offline {
		return time.Time{}
	}
	return m.downSince
}

// Resume forgets recent samples, for use after the PC slept. An outage already
// announced stays open so that its recovery is still reported.
func (m *Monitor) Resume() {
	m.window = nil
	m.fails, m.oks, m.weakCount = 0, 0, 0
	m.slow = false
	if m.state == Online {
		m.state = Checking
	}
}

// RouterSeen reports whether the router has ever answered; some routers ignore ping.
func (m *Monitor) RouterSeen() bool { return m.gatewaySeen }

// Reason describes the most likely cause of a failed probe.
func (m *Monitor) Reason(p Probe) string {
	switch {
	case !p.Connected:
		return "Not connected: Wi-Fi is off or the cable is unplugged."
	case p.GatewayOK:
		return "Router answers, so the internet line or provider is down."
	case m.gatewaySeen:
		return "Router not answering: check Wi-Fi or the local network."
	}
	return "Internet servers are not answering."
}

// Add records a probe and returns what changed.
func (m *Monitor) Add(now time.Time, p Probe) []Event {
	if p.GatewayOK {
		m.gatewaySeen = true
	}
	var out []Event
	if p.OK {
		m.oks++
		m.fails = 0
		switch {
		case m.state == Offline && m.oks >= m.T.UpAfter:
			m.state = Online
			m.window = nil // the outage must not count as packet loss afterwards
			out = append(out, Event{Kind: Up, At: now, Since: m.downSince, Duration: now.Sub(m.downSince)})
		case m.state == Checking:
			m.state = Online
		}
	} else {
		if m.fails == 0 {
			m.failedSince = now
		}
		m.fails++
		m.oks = 0
		if m.state != Offline && m.fails >= m.T.DownAfter {
			m.state = Offline
			m.downSince = m.failedSince
			m.slow = false
			out = append(out, Event{Kind: Down, At: now, Since: m.downSince, Reason: m.Reason(p)})
		}
	}
	if m.state == Offline {
		return out
	}

	if p.Busy {
		return out
	}
	m.window = append(m.window, p)
	if n := len(m.window) - m.T.Window; n > 0 {
		m.window = m.window[n:]
	}
	// judge speed only with enough samples, and not while an outage may be starting
	if len(m.window) < m.T.Window/2 || m.fails > 0 {
		return out
	}
	s := m.Stats()
	switch {
	case !m.slow && (s.Avg >= m.T.SlowRTT || s.Loss >= m.T.SlowLoss):
		m.slow = true
		if m.lastSlowAt.IsZero() || now.Sub(m.lastSlowAt) >= m.T.SlowEvery {
			m.lastSlowAt = now
			out = append(out, Event{Kind: Slow, At: now, Stats: s})
		}
	case m.slow && s.Avg < m.T.SlowRTT*3/4 && s.Loss < m.T.SlowLoss/2: // gap avoids flapping
		m.slow = false
		out = append(out, Event{Kind: SlowCleared, At: now, Stats: s})
	}
	return out
}

// weakReadings is how many low readings in a row it takes to warn.
const weakReadings = 5

// AddSignal records a Wi-Fi signal reading (percent). One warning is given until the
// signal has clearly recovered.
func (m *Monitor) AddSignal(now time.Time, percent int) []Event {
	switch {
	case percent <= m.T.WeakSignal:
		m.weakCount++
		if !m.weak && m.weakCount >= weakReadings {
			m.weak = true
			return []Event{{Kind: WeakSignal, At: now, Signal: percent}}
		}
	case percent >= m.T.WeakSignal+15:
		m.weakCount, m.weak = 0, false
	default:
		m.weakCount = 0
	}
	return nil
}

// Stats summarises the probes in the window.
func (m *Monitor) Stats() Stats {
	var s Stats
	var sum, diff, prev time.Duration
	var ok, diffs, sent, lost int
	for _, p := range m.window {
		sent += p.Sent
		lost += p.Lost
		if !p.OK {
			continue
		}
		if ok > 0 {
			d := p.RTT - prev
			if d < 0 {
				d = -d
			}
			diff += d
			diffs++
		}
		prev = p.RTT
		sum += p.RTT
		ok++
		s.Last = p.RTT
	}
	s.Count = len(m.window)
	if ok > 0 {
		s.Avg = sum / time.Duration(ok)
	}
	if diffs > 0 {
		s.Jitter = diff / time.Duration(diffs)
	}
	if sent > 0 {
		s.Loss = float64(lost) / float64(sent) * 100
	}
	return s
}
