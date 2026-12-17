package provider

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slymanmrcan/salter/internal/runner"
)

func copyFile(t *testing.T, src, dst string) {
	t.Helper()
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func newTestLaunchd(t *testing.T) (*Launchd, *runner.Fake) {
	t.Helper()
	td := filepath.Join("testdata", "macos27")
	user, sys := t.TempDir(), t.TempDir()
	for _, f := range []string{"com.example.englishdaily.plist", "com.google.keystone.agent.plist", "sh.brew.ollama.plist", "com.epicgames.launcher.plist"} {
		copyFile(t, filepath.Join(td, f), filepath.Join(user, f))
	}
	os.WriteFile(filepath.Join(sys, "com.vendor.agent.plist"), []byte(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>Label</key><string>com.vendor.agent</string></dict></plist>`), 0o644)

	f := runner.NewFake()
	f.Set("launchctl print gui/501", string(golden(t, "print_gui.txt")), 0)
	return &Launchd{R: f, UID: 501, UserDir: user, SystemDir: sys}, f
}

func TestLaunchdList(t *testing.T) {
	l, _ := newTestLaunchd(t)
	items, err := l.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]Item{}
	for _, it := range items {
		m[it.Label] = it
		if strings.HasPrefix(it.Label, "sh.brew.") || strings.HasPrefix(it.Label, "application.") {
			t.Errorf("%s brew/apps'e ait, launchd'de görünmemeli", it.Label)
		}
	}

	ed := m["com.example.englishdaily"]
	if ed.Locked() || ed.State != Loaded || !strings.Contains(ed.Note, "127") || ed.ID != "launchd:com.example.englishdaily" {
		t.Errorf("englishdaily = %+v", ed)
	}
	if ks := m["com.google.keystone.agent"]; ks.State != Stopped || !strings.Contains(ks.Note, "Label yok") {
		t.Errorf("keystone = %+v", ks)
	}
	if v := m["com.vendor.agent"]; v.Lock == "" {
		t.Errorf("/Library ajanı kilitli olmalı: %+v", v)
	}
	if w := m["com.github.facebook.watchman"]; w.State != Running || w.PID != 1126 || w.Lock == "" {
		// plist'i test kullanıcı dizininde yok → uygulama tarafından yüklenmiş sayılır
		t.Errorf("watchman = %+v", w)
	}
	if a := m["com.apple.Finder"]; !a.Protected || !a.Locked() {
		t.Errorf("com.apple.* korumalı olmalı: %+v", a)
	}
}

func TestLaunchdListErrors(t *testing.T) {
	l, f := newTestLaunchd(t)
	f.Set("launchctl print gui/501", "", 113)
	if _, err := l.List(context.Background()); err == nil {
		t.Error("sıfırdan farklı çıkış hata olmalı")
	}
	f.Set("launchctl print gui/501", "tamamen farklı bir format\n", 0)
	if _, err := l.List(context.Background()); err == nil {
		t.Error("tanınmayan format hata olmalı")
	}
}

func TestBTMListAndAnnotations(t *testing.T) {
	f := runner.NewFake()
	f.Set("sfltool dumpbtm", string(golden(t, "sfltool_dumpbtm.txt")), 0)
	b := &BTM{R: f, UID: 501}
	items, err := b.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 {
		t.Fatal("öğe yok")
	}
	for _, it := range items {
		if it.Lock == "" {
			t.Errorf("BTM öğeleri salt okunur olmalı: %+v", it)
		}
		if strings.HasPrefix(it.Note, "legacy") {
			t.Errorf("legacy öğeler launchd'de, BTM'de gösterilmemeli: %+v", it)
		}
	}
	if _, ok := b.Annotations()["sh.brew.ollama"]; !ok {
		t.Error("ollama için 'arka plan izni kapalı' notu bekleniyordu")
	}

	f.Set("sfltool dumpbtm", "", 1)
	if _, err := b.List(context.Background()); err == nil || !strings.Contains(err.Error(), "sudo") {
		t.Errorf("root hatası sudo'dan bahsetmeli: %v", err)
	}
}

func TestAppsList(t *testing.T) {
	f := runner.NewFake()
	f.Set("lsappinfo list", string(golden(t, "lsappinfo_list.txt")), 0)
	items, err := (&Apps{R: f}).List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	m := byName(items)
	if _, ok := m["OrbStack"]; ok {
		t.Error("OrbStack apps'te değil orbstack provider'ında olmalı")
	}
	if _, ok := m["Claude Helper"]; ok {
		t.Error("başka bir .app içindeki helper'lar listelenmemeli")
	}
	if _, ok := m["universalaccessd"]; ok {
		t.Error("BackgroundOnly süreçler listelenmemeli")
	}
	if fi := m["Finder"]; !fi.Protected {
		t.Errorf("Finder korumalı olmalı: %+v", fi)
	}
	if br := m["Brave Browser"]; br.Locked() || br.PID == 0 || br.ID != "apps:com.brave.Browser" {
		t.Errorf("Brave = %+v", br)
	}
}

func TestOrbStackUnavailable(t *testing.T) {
	f := runner.NewFake()
	f.Missing["orbctl"] = true
	g := Collect(context.Background(), []Provider{&OrbStack{R: f}})
	if g[0].Available || g[0].Err != "" || len(g[0].Items) != 0 {
		t.Errorf("orbctl yokken grup sessizce devre dışı olmalı: %+v", g[0])
	}
	if len(f.Calls) != 0 {
		t.Errorf("hiç komut çalışmamalı: %v", f.Calls)
	}
}

type panicky struct{}

func (panicky) Name() string                         { return "panicky" }
func (panicky) Available(context.Context) bool       { return true }
func (panicky) List(context.Context) ([]Item, error) { panic("parser patladı") }

type failing struct{}

func (failing) Name() string                         { return "failing" }
func (failing) Available(context.Context) bool       { return true }
func (failing) List(context.Context) ([]Item, error) { return nil, errors.New("komut yok") }

func TestCollectIsolatesFailures(t *testing.T) {
	f := runner.NewFake()
	f.Set("brew services info --all --json", string(golden(t, "brew_services_info_all.json")), 0)
	f.Set("sfltool dumpbtm", string(golden(t, "sfltool_dumpbtm.txt")), 0)
	gs := Collect(context.Background(), []Provider{panicky{}, failing{}, &Brew{R: f}, &BTM{R: f, UID: 501}})

	if !strings.Contains(gs[0].Err, "panic") {
		t.Errorf("panik yakalanmalı: %+v", gs[0])
	}
	if gs[1].Err != "komut yok" {
		t.Errorf("hata grupta görünmeli: %+v", gs[1])
	}
	if gs[2].Err != "" || len(gs[2].Items) != 5 {
		t.Errorf("brew diğerlerinden etkilenmemeli: %+v", gs[2])
	}
	ollama := byName(gs[2].Items)["ollama"]
	if !strings.Contains(ollama.Note, "arka plan izni kapalı") {
		t.Errorf("BTM notu brew öğesine düşmeli: %+v", ollama)
	}
}
