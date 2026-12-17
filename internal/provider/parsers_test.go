package provider

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func golden(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "macos27", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseLaunchctlPrint(t *testing.T) {
	dom, err := parseLaunchctlPrint(golden(t, "print_gui.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if len(dom.Services) != 475 { // çıktıdaki "service count = 475"
		t.Errorf("servis sayısı = %d, 475 bekleniyordu", len(dom.Services))
	}
	got := map[string]launchdService{}
	for _, s := range dom.Services {
		got[s.Label] = s
	}
	if s := got["sh.brew.caddy"]; s.PID != 1140 {
		t.Errorf("caddy pid = %d", s.PID)
	}
	if s := got["com.example.englishdaily"]; s.PID != 0 || s.LastExit != 127 {
		t.Errorf("englishdaily = %+v", s)
	}
	if !dom.Disabled["org.pqrs.karabiner.NotificationWindow"] {
		t.Error("NotificationWindow disabled olmalı")
	}
	if d, ok := dom.Disabled["sh.brew.caddy"]; !ok || d {
		t.Error("caddy enabled olarak listelenmeli")
	}
}

func TestParseLaunchctlPrintBadInput(t *testing.T) {
	for _, in := range []string{"", "Bad request.\n", "gui/501 = {\n\tservices = {\n\t\tçöp satır\n"} {
		dom, err := parseLaunchctlPrint([]byte(in))
		if strings.Contains(in, "services") {
			// yarım çıktı: hata yok ama çöp satır servis sayılmamalı
			if err != nil || len(dom.Services) != 0 {
				t.Errorf("%q: err=%v servis=%d", in, err, len(dom.Services))
			}
			continue
		}
		if err == nil {
			t.Errorf("%q için hata bekleniyordu", in)
		}
	}
}

func TestReadAgentPlist(t *testing.T) {
	a := readAgentPlist(filepath.Join("testdata", "macos27", "com.example.englishdaily.plist"))
	if a.Label != "com.example.englishdaily" || a.Problem != "" {
		t.Errorf("%+v", a)
	}
	// Boş dict, Label yok: dosya adına düşmeli.
	a = readAgentPlist(filepath.Join("testdata", "macos27", "com.google.keystone.agent.plist"))
	if a.Label != "com.google.keystone.agent" || a.Problem == "" {
		t.Errorf("%+v", a)
	}
	bad := filepath.Join(t.TempDir(), "bozuk.plist")
	os.WriteFile(bad, []byte("<plist><dict><key>"), 0o644)
	if a = readAgentPlist(bad); a.Problem != "plist bozuk" || a.Label != "bozuk" {
		t.Errorf("%+v", a)
	}
}

func TestParseBrewServices(t *testing.T) {
	items, err := parseBrewServices(golden(t, "brew_services_info_all.json"))
	if err != nil {
		t.Fatal(err)
	}
	m := byName(items)
	if c := m["caddy"]; c.State != Running || c.PID != 1140 || c.Label != "sh.brew.caddy" || c.ID != "brew:caddy" {
		t.Errorf("caddy = %+v", c)
	}
	if o := m["ollama"]; o.State != Stopped || o.PID != 0 {
		t.Errorf("ollama = %+v", o)
	}
	if len(items) != 5 {
		t.Errorf("öğe sayısı = %d", len(items))
	}
}

func TestParseBrewServicesEdgeCases(t *testing.T) {
	if _, err := parseBrewServices([]byte("Error: bir şey oldu")); err == nil {
		t.Error("bozuk JSON hata vermeli")
	}
	items, err := parseBrewServices([]byte(`[
	  {"name":"pg","status":"error","exit_code":1},
	  {"name":"dns","status":"started","user":"root","file":"/Library/LaunchDaemons/sh.brew.dns.plist"},
	  {"name":"x","status":"yeni-bir-durum","ekstra_alan":true}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	m := byName(items)
	if m["pg"].State != Failed || !strings.Contains(m["pg"].Note, "1") {
		t.Errorf("pg = %+v", m["pg"])
	}
	if !m["dns"].NeedsSudo || !m["dns"].Locked() {
		t.Errorf("dns = %+v", m["dns"])
	}
	if m["x"].State != Unknown {
		t.Errorf("x = %+v", m["x"])
	}
}

func TestParseOrbStatus(t *testing.T) {
	cases := []struct {
		out  string
		exit int
		want State
	}{
		{"Running\n", 0, Running},
		{"Stopped\n", 1, Stopped},
		{"Starting\n", 2, Loaded},
		{"", 1, Stopped},          // metin yok, koda düş
		{"Çalışıyor", 0, Running}, // yerelleştirilmiş/değişmiş metin
		{"???", 7, Unknown},
	}
	for _, c := range cases {
		if got, _ := parseOrbStatus(c.out, c.exit); got != c.want {
			t.Errorf("(%q,%d) = %s, %s bekleniyordu", c.out, c.exit, got, c.want)
		}
	}
}

func TestParseDumpBTM(t *testing.T) {
	recs, err := parseDumpBTM(golden(t, "sfltool_dumpbtm.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 83 { // çıktıda 83 "Type:" satırı var
		t.Errorf("kayıt sayısı = %d", len(recs))
	}
	var ollama *btmRecord
	for i := range recs {
		if recs[i].UID == 501 && recs[i].Label() == "sh.brew.ollama" {
			ollama = &recs[i]
		}
	}
	if ollama == nil {
		t.Fatal("ollama kaydı bulunamadı")
	}
	if ollama.Type != "legacy agent" || !ollama.Enabled || ollama.Allowed {
		t.Errorf("ollama = %+v", *ollama)
	}
}

func TestParseDumpBTMBadInput(t *testing.T) {
	if _, err := parseDumpBTM([]byte("sfltool: Operation not permitted\n")); err == nil {
		t.Error("tanınmayan çıktı hata vermeli")
	}
	// Alanı eksik/fazla öğe çökertmemeli.
	recs, err := parseDumpBTM([]byte(" Records for UID 501 : X\n #1:\n  Garip Alan: ne\n  Name: Tek\n"))
	if err != nil || len(recs) != 1 || recs[0].Name != "Tek" {
		t.Errorf("recs=%+v err=%v", recs, err)
	}
}

func TestParseDisposition(t *testing.T) {
	cases := map[string][2]bool{
		"[enabled, allowed, notified] (0xb)":                           {true, true},
		"[enabled, disallowed, not notified] (0x1)":                    {true, false},
		"[disabled, allowed, notified] (pending authorization) (0x1a)": {false, true},
		"bozuk": {false, false},
	}
	for in, want := range cases {
		e, a := parseDisposition(in)
		if e != want[0] || a != want[1] {
			t.Errorf("%q = %v,%v", in, e, a)
		}
	}
}

func TestParseLsappinfo(t *testing.T) {
	apps, err := parseLsappinfo(golden(t, "lsappinfo_list.txt"))
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]lsApp{}
	for _, a := range apps {
		m[a.Name] = a
	}
	if f := m["Finder"]; f.Type != "Foreground" || f.BundleID != "com.apple.finder" || f.PID == 0 {
		t.Errorf("Finder = %+v", f)
	}
	if u := m["universalaccessd"]; u.BundleID != "" || u.Type != "BackgroundOnly" {
		t.Errorf("universalaccessd = %+v", u)
	}
	if _, err := parseLsappinfo([]byte("beklenmedik çıktı\n")); err == nil {
		t.Error("tanınmayan çıktı hata vermeli")
	}
}

func byName(items []Item) map[string]Item {
	m := map[string]Item{}
	for _, it := range items {
		m[it.Name] = it
	}
	return m
}
