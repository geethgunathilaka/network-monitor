package netmon

// Data used by each app, and the short speed figures of the tray icon.

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// AppUsage is the data one app sent and received.
type AppUsage struct {
	Name     string
	Down, Up uint64
}

// AppRow is one app's use lately and since midnight.
type AppRow struct {
	Name          string
	Recent, Today AppUsage
}

// friendly gives well-known programs the name people use for them.
var friendly = map[string]string{
	"chrome": "Chrome", "msedge": "Edge", "msedgewebview2": "Edge WebView", "firefox": "Firefox",
	"code": "VS Code", "claude": "Claude", "claude-usage-meter": "Claude Usage Meter", "network-monitor": "This app", "ms-teams": "Teams",
	"teams": "Teams", "outlook": "Outlook", "olk": "Outlook", "onedrive": "OneDrive",
	"googledrivefs": "Google Drive", "anydesk": "AnyDesk", "whatsappdesktop": "WhatsApp",
	"whatsapp": "WhatsApp", "svchost": "Windows services", "system": "Windows",
}

// AppName turns what Windows calls an app (a name, a program path or a Store package
// such as "5319275A.WhatsAppDesktop_cv1g1gvanyjgm") into a readable one.
func AppName(name, id string) string {
	s := strings.TrimSpace(name)
	if s == "" {
		s = strings.TrimSpace(id)
	}
	if i := strings.LastIndexAny(s, `\/`); i >= 0 {
		s = s[i+1:]
	}
	if strings.HasSuffix(strings.ToLower(s), ".exe") {
		s = s[:len(s)-4]
	} else if i := strings.LastIndexByte(s, '_'); i > 0 && len(s)-i-1 == 13 { // a package family
		s = s[:i]
		if j := strings.LastIndexByte(s, '.'); j >= 0 {
			s = s[j+1:]
		}
	}
	if s == "" {
		return "Windows"
	}
	if f, ok := friendly[strings.ToLower(s)]; ok {
		return f
	}
	return s
}

// SumApps adds up the entries that share a name.
func SumApps(list []AppUsage) map[string]AppUsage {
	sum := map[string]AppUsage{}
	for _, a := range list {
		t := sum[a.Name]
		t.Name, t.Down, t.Up = a.Name, t.Down+a.Down, t.Up+a.Up
		sum[a.Name] = t
	}
	return sum
}

// RankApps lines up what each app used lately and today: the busiest lately first,
// then the biggest users of the day. Apps that used nothing are left out.
func RankApps(recent, today []AppUsage) []AppRow {
	r, t := SumApps(recent), SumApps(today)
	var rows []AppRow
	for name := range r {
		if _, ok := t[name]; !ok {
			t[name] = AppUsage{Name: name}
		}
	}
	for name, u := range t {
		row := AppRow{Name: name, Recent: r[name], Today: u}
		if row.Recent.Down+row.Recent.Up+u.Down+u.Up > 0 {
			rows = append(rows, row)
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if x, y := a.Recent.Down+a.Recent.Up, b.Recent.Down+b.Recent.Up; x != y {
			return x > y
		}
		if x, y := a.Today.Down+a.Today.Up, b.Today.Down+b.Today.Up; x != y {
			return x > y
		}
		return a.Name < b.Name
	})
	return rows
}

// ShortRate is a speed in Mbps in at most three characters or so, for the tray icon:
// "0", ".4", "3.2", "48", "180", "1.2G".
func ShortRate(bps float64) string {
	v := bps / 1e6
	switch {
	case v < 0.05:
		return "0"
	case v < 0.95:
		return fmt.Sprintf(".%.0f", math.Round(v*10))
	case v < 9.95:
		return fmt.Sprintf("%.1f", v)
	case v < 999.5:
		return fmt.Sprintf("%.0f", v)
	}
	return fmt.Sprintf("%.1fG", v/1000)
}
