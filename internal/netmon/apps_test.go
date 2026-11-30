package netmon

import "testing"

func TestAppName(t *testing.T) {
	for _, c := range []struct{ name, id, want string }{
		{"chrome.exe", "", "Chrome"},
		{"", `\Device\HarddiskVolume3\Apps\my_tool.exe`, "my_tool"},
		{"", "5319275A.WhatsAppDesktop_cv1g1gvanyjgm", "WhatsApp"},
		{"Claude_pzs8sxrjxfjjc", "", "Claude"},
		{"claude-usage-meter.exe", "", "Claude Usage Meter"},
		{"network-monitor.exe", "", "This app"},
		{"", "", "Windows"},
	} {
		if got := AppName(c.name, c.id); got != c.want {
			t.Errorf("AppName(%q, %q) = %q, want %q", c.name, c.id, got, c.want)
		}
	}
}

func TestRankApps(t *testing.T) {
	rows := RankApps(
		[]AppUsage{{"Claude", 5, 1}, {"Chrome", 100, 10}, {"Claude", 5, 1}},
		[]AppUsage{{"Chrome", 500, 50}, {"Claude", 20, 2}, {"OneDrive", 900, 0}, {"Idle", 0, 0}},
	)
	if len(rows) != 3 || rows[0].Name != "Chrome" || rows[1].Name != "Claude" || rows[2].Name != "OneDrive" {
		t.Fatalf("%+v", rows)
	}
	if rows[1].Recent.Down != 10 || rows[1].Recent.Up != 2 {
		t.Fatalf("entries of one app must add up: %+v", rows[1])
	}
}

func TestShortRate(t *testing.T) {
	for bps, want := range map[float64]string{0: "0", 40e3: "0", 400e3: ".4", 960e3: "1.0", 3.24e6: "3.2", 9.97e6: "10", 48.4e6: "48", 180e6: "180", 1.2e9: "1.2G"} {
		if got := ShortRate(bps); got != want {
			t.Errorf("ShortRate(%v) = %q, want %q", bps, got, want)
		}
	}
}
