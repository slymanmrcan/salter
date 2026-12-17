package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/slymanmrcan/salter/internal/action"
	"github.com/slymanmrcan/salter/internal/provider"
	"github.com/slymanmrcan/salter/internal/runner"
)

// newActionModel: listeleme sahte stub'lardan, aksiyon planları gerçek
// planlayıcılardan, komutlar act runner'ına gider.
func newActionModel(t *testing.T, act runner.Runner, dry, confirm bool) (Model, *stub) {
	t.Helper()
	brew := &stub{name: "brew", items: []provider.Item{
		item("brew", "caddy", provider.Running),
		item("brew", "mailpit", provider.Stopped),
	}}
	ld := &stub{name: "launchd", items: []provider.Item{
		item("launchd", "com.example.daily", provider.Loaded),
		{ID: "launchd:com.apple.Finder", Name: "com.apple.Finder", Label: "com.apple.Finder", Source: "launchd", State: provider.Running, Protected: true},
	}}
	apps := &stub{name: "apps", items: []provider.Item{
		{ID: "apps:com.anthropic.claudefordesktop", Name: "Claude", Label: "com.anthropic.claudefordesktop", Source: "apps", State: provider.Running},
	}}
	exec := action.New(act, dry, action.Self{}, []provider.Provider{
		&provider.Brew{}, &provider.Launchd{UID: 501, UserDir: t.TempDir()}, &provider.Apps{},
	})
	m := New(Options{Fast: []provider.Provider{brew, ld, apps}, Refresh: 3 * time.Second, SlowRefresh: time.Minute,
		Exec: exec, Confirm: confirm})
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	m = run(t, nm.(Model), m.Init())
	return m, brew
}

func TestSpaceConfirmCancel(t *testing.T) {
	f := runner.NewFake()
	m, _ := newActionModel(t, f, false, true)
	m = press(t, m, "space") // imleç caddy'de (çalışıyor) → durdur
	out := plain(m)
	if !strings.Contains(out, "Onay") || !strings.Contains(out, "$ brew services stop caddy") || !strings.Contains(out, "durdur") {
		t.Fatalf("onay ekranı bekleniyordu:\n%s", out)
	}
	m = press(t, m, "n")
	if strings.Contains(plain(m), "Onay") || !strings.Contains(plain(m), "vazgeçildi") {
		t.Errorf("vazgeçilmeli:\n%s", plain(m))
	}
	if len(f.Calls) != 0 {
		t.Errorf("vazgeçince komut çalışmamalı: %v", f.Calls)
	}
}

func TestSpaceConfirmRun(t *testing.T) {
	f := runner.NewFake()
	f.Set("brew services start mailpit", "", 0)
	m, brew := newActionModel(t, f, false, true)
	before := brew.calls
	m = press(t, m, "down", "space") // mailpit (durmuş) → başlat
	if !strings.Contains(plain(m), "$ brew services start mailpit") {
		t.Fatalf("onay ekranı:\n%s", plain(m))
	}
	m = press(t, m, "y")
	if strings.Join(f.Calls, "|") != "brew services start mailpit" {
		t.Errorf("calls = %v", f.Calls)
	}
	if !strings.Contains(plain(m), "mailpit: başlat ✓") {
		t.Errorf("başarı durumu bekleniyordu:\n%s", plain(m))
	}
	if brew.calls <= before {
		t.Error("aksiyondan sonra liste yenilenmeli")
	}
}

func TestActionFailureShown(t *testing.T) {
	f := runner.NewFake()
	f.Results["brew services stop caddy"] = runner.Result{ExitCode: 1, Stderr: []byte("Error: caddy kapanmadı")}
	m, _ := newActionModel(t, f, false, false) // confirm kapalı: doğrudan çalışır
	m = press(t, m, "space")
	if out := plain(m); !strings.Contains(out, "✗") || !strings.Contains(out, "caddy kapanmadı") {
		t.Errorf("hata gösterilmeli:\n%s", out)
	}
}

func TestLockedItemsNeverReachRunnerFromTUI(t *testing.T) {
	f := runner.NewFake()
	m, _ := newActionModel(t, f, false, false) // onay kapalı olsa bile
	m = press(t, m, "a")                       // korumalıları göster
	for _, name := range []string{"com.apple.Finder", "Claude"} {
		m = press(t, m, "g")
		for i := 0; i < 10 && m.selected() != nil && m.selected().Name != name; i++ {
			m = press(t, m, "down")
		}
		if it := m.selected(); it == nil || it.Name != name {
			t.Fatalf("%s seçilemedi", name)
		}
		if !m.selected().Locked() {
			t.Errorf("%s kilitli görünmeli", name)
		}
		for _, k := range []string{"space", "d", "y", "enter"} {
			m = press(t, m, k)
			if strings.Contains(plain(m), "Onay") {
				t.Fatalf("%s için onay ekranı açılmamalı", name)
			}
		}
	}
	if len(f.Calls) != 0 {
		t.Fatalf("kilitli öğeler runner'a ulaştı: %v", f.Calls)
	}
}

func TestDryRunTUI(t *testing.T) {
	dry := &runner.DryRun{}
	m, _ := newActionModel(t, dry, true, true)
	if !strings.Contains(plain(m), "DRY-RUN") {
		t.Error("başlıkta DRY-RUN rozeti olmalı")
	}
	m = press(t, m, "space")
	if !strings.Contains(plain(m), "hiçbir şey çalışmayacak") {
		t.Errorf("onayda dry-run uyarısı:\n%s", plain(m))
	}
	m = press(t, m, "enter")
	if !strings.Contains(plain(m), "[dry-run] çalıştırılmadı: brew services stop caddy") {
		t.Errorf("dry-run özeti:\n%s", plain(m))
	}
	if strings.Join(dry.Calls, "|") != "brew services stop caddy" {
		t.Errorf("dry calls = %v", dry.Calls)
	}
}

func TestPersistKey(t *testing.T) {
	f := runner.NewFake()
	m, _ := newActionModel(t, f, false, true)
	m = press(t, m, "d") // caddy: brew
	if !strings.Contains(plain(m), "yalnızca launchd") {
		t.Errorf("brew'da d reddedilmeli:\n%s", plain(m))
	}
	m = press(t, m, "down", "down", "d") // com.example.daily
	if !strings.Contains(plain(m), "$ launchctl disable gui/501/com.example.daily") {
		t.Errorf("disable onayı:\n%s", plain(m))
	}
	m = press(t, m, "esc")
	if strings.Contains(plain(m), "$ launchctl disable") {
		t.Errorf("esc onay ekranını kapatmadı:\n%s", plain(m))
	}
	if len(f.Calls) != 0 {
		t.Errorf("calls = %v", f.Calls)
	}
}
