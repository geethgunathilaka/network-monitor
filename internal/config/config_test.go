package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSpeedTestSwitch(t *testing.T) {
	c := Default()
	c.ToggleSpeedTest() // never chosen: hourly, the lighter choice
	if c.NetSpeedTestMinutes != 60 {
		t.Fatal(c.NetSpeedTestMinutes)
	}
	c.SetSpeedTest(15)
	c.ToggleSpeedTest()
	if c.NetSpeedTestMinutes != 0 || c.NetSpeedTestLast != 15 {
		t.Fatalf("off %d, remembered %d", c.NetSpeedTestMinutes, c.NetSpeedTestLast)
	}
	c.ToggleSpeedTest()
	if c.NetSpeedTestMinutes != 15 {
		t.Fatal(c.NetSpeedTestMinutes)
	}
}

func TestCarryOver(t *testing.T) {
	old, dir := t.TempDir(), filepath.Join(t.TempDir(), "new")
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(old, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("config.json", `{"claudeAiSessionKey":"secret","widgetPosition":"bottom-right","netSpeedTestMinutes":30,"netEnabled":true,"alertSound":false}`)
	write("network-usage.json", `{"days":{}}`)
	c := carryOver(old, dir)
	if c.NetSpeedTestMinutes != 30 || c.AlertSound {
		t.Fatalf("settings not carried over: %+v", c)
	}
	if c.WidgetPosition != "top-right" || !c.NetBadge || c.NetBadgeMinKbps != 50 {
		t.Fatalf("the new meter keeps its own place and defaults: %+v", c)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "network-usage.json")); err != nil || !strings.Contains(string(b), "days") {
		t.Fatal("history not copied", err)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if b, _ := os.ReadFile(filepath.Join(dir, e.Name())); strings.Contains(string(b), "secret") {
			t.Fatal("the sign-in key was copied into " + e.Name())
		}
	}
	if _, err := os.Stat(filepath.Join(old, "network-usage.json")); err != nil {
		t.Fatal("the original must stay")
	}
}
