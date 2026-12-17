package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slymanmrcan/salter/internal/action"
	"github.com/slymanmrcan/salter/internal/provider"
	"github.com/slymanmrcan/salter/internal/runner"
	"github.com/slymanmrcan/salter/internal/state"
)

func withState(t *testing.T, m Model) (Model, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "state.json")
	m.opt.StatePath = path
	return m, path
}

// space ile başlatma kaydedilir, R önizler ve geri alır, state temizlenir.
func TestSpaceRecordsThenRestoreKey(t *testing.T) {
	f := runner.NewFake()
	f.Set("brew services start mailpit", "", 0)
	f.Set("brew services stop mailpit", "", 0)
	m, brew := newActionModel(t, f, false, false)
	m, path := withState(t, m)

	m = press(t, m, "down", "space") // mailpit başlat
	st, err := state.Load(path)
	if err != nil || len(st.Changes) != 1 || st.Changes[0].ID != "brew:mailpit" ||
		st.Changes[0].Before != provider.Stopped || st.Changes[0].Profile != "" {
		t.Fatalf("state: %+v %v", st, err)
	}

	brew.items[1].State = provider.Running
	m = press(t, m, "r")
	m = press(t, m, "R")
	out := plain(m)
	for _, want := range []string{"Restore", "$ brew services stop mailpit", "1 değişecek"} {
		if !strings.Contains(out, want) {
			t.Errorf("önizlemede %q yok:\n%s", want, out)
		}
	}
	if len(f.Calls) != 1 {
		t.Fatalf("önizleme komut çalıştırdı: %v", f.Calls)
	}
	m = press(t, m, "y")
	if strings.Join(f.Calls, "|") != "brew services start mailpit|brew services stop mailpit" {
		t.Errorf("calls = %v", f.Calls)
	}
	if !strings.Contains(plain(m), "restore: 1 ✓") {
		t.Errorf("özet:\n%s", plain(m))
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("state.json silinmeliydi: %v", err)
	}
	if arch, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "state-*.json")); len(arch) != 1 {
		t.Errorf("arşiv = %v", arch)
	}
}

func TestRestoreKeyEmptyAndCancel(t *testing.T) {
	f := runner.NewFake()
	m, path := withState(t, func() Model { m, _ := newActionModel(t, f, false, true); return m }())
	m = press(t, m, "R")
	if !strings.Contains(plain(m), "geri alınacak bir şey yok") {
		t.Errorf("boş state:\n%s", plain(m))
	}

	st := &state.State{Version: state.Version}
	st.Record(state.Change{ID: "brew:caddy", Source: "brew", Name: "caddy", Action: provider.Stop, Before: provider.Stopped})
	if err := st.Save(path); err != nil {
		t.Fatal(err)
	}
	m = press(t, m, "R") // caddy çalışıyor, önceki durum durmuş → durdur
	if !strings.Contains(plain(m), "$ brew services stop caddy") {
		t.Fatalf("önizleme:\n%s", plain(m))
	}
	m = press(t, m, "esc")
	if len(f.Calls) != 0 || strings.Contains(plain(m), "Restore") {
		t.Errorf("vazgeçince hiçbir şey çalışmamalı: %v\n%s", f.Calls, plain(m))
	}
	if st, _ := state.Load(path); len(st.Changes) != 1 {
		t.Errorf("state değişmemeli: %+v", st)
	}
}

// Kayıtlar zaten eski halindeyse restore komut çalıştırmadan state'i temizler.
func TestRestoreAlreadyClearsState(t *testing.T) {
	f := runner.NewFake()
	m, path := withState(t, func() Model { m, _ := newActionModel(t, f, false, true); return m }())
	st := &state.State{Version: state.Version}
	st.Record(state.Change{ID: "brew:caddy", Source: "brew", Name: "caddy", Action: provider.Stop, Before: provider.Running})
	if err := st.Save(path); err != nil {
		t.Fatal(err)
	}
	m = press(t, m, "R")
	if !strings.Contains(plain(m), "kayıtları temizle") {
		t.Fatalf("önizleme:\n%s", plain(m))
	}
	press(t, m, "y")
	if len(f.Calls) != 0 {
		t.Errorf("calls = %v", f.Calls)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("state.json silinmeliydi: %v", err)
	}
}

func TestCorruptStateBlocksSpace(t *testing.T) {
	f := runner.NewFake()
	f.Set("brew services stop caddy", "", 0)
	m, path := withState(t, func() Model { m, _ := newActionModel(t, f, false, false); return m }())
	if err := os.WriteFile(path, []byte("{bozuk"), 0o600); err != nil {
		t.Fatal(err)
	}
	m = press(t, m, "space")
	if len(f.Calls) != 0 || !strings.Contains(plain(m), "state.json okunamadı, işlem yapılmadı") {
		t.Errorf("calls=%v\n%s", f.Calls, plain(m))
	}
}

func TestPersistToggleNotRecorded(t *testing.T) {
	f := runner.NewFake()
	f.Set("launchctl disable gui/501/com.example.daily", "", 0)
	m, path := withState(t, func() Model { m, _ := newActionModel(t, f, false, false); return m }())
	press(t, m, "down", "down", "d")
	if len(f.Calls) != 1 {
		t.Fatalf("calls = %v", f.Calls)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("disable kaydedilmemeli: %v", err)
	}
}

func TestDryRunNotRecorded(t *testing.T) {
	m, path := withState(t, func() Model { m, _ := newActionModel(t, &runner.DryRun{}, true, false); return m }())
	press(t, m, "space")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("dry-run kaydetmemeli: %v", err)
	}
}

func TestPortWarningAfterStart(t *testing.T) {
	portDelay = 0
	f := runner.NewFake()
	f.Set("brew services start mailpit", "", 0)
	m, brew := newActionModel(t, f, false, false)
	var gotPID int
	m.opt.Ports = func(_ context.Context, pid int) ([]string, error) {
		gotPID = pid
		return []string{"tüm ağ arayüzlerinde dinliyor (*:1025)"}, nil
	}
	m = press(t, m, "down", "space")
	// Aksiyondan sonraki yenilemede pid henüz yok: kontrol yapılmaz, deneme hakkı azalır (3 → 2).
	if m.watch["brew:mailpit"] != 2 {
		t.Fatalf("başlatılan öğe izlenmeli: %v", m.watch)
	}
	if cmds := m.portChecks(); len(cmds) != 0 || m.watch["brew:mailpit"] != 1 {
		t.Fatalf("cmds=%d watch=%v", len(cmds), m.watch)
	}
	brew.items[1].State, brew.items[1].PID = provider.Running, 4242
	m = press(t, m, "r")
	m.watch = map[string]int{"brew:mailpit": 3} // r'deki fastMsg kontrol komutunu (run yok sayıyor) tüketti
	cmds := m.portChecks()
	if len(cmds) != 1 || len(m.watch) != 0 {
		t.Fatalf("cmds=%d watch=%v", len(cmds), m.watch)
	}
	nm, _ := m.Update(cmds[0]())
	m = nm.(Model)
	if gotPID != 4242 || !strings.Contains(plain(m), "⚠ mailpit: tüm ağ arayüzlerinde dinliyor (*:1025)") {
		t.Errorf("pid=%d\n%s", gotPID, plain(m))
	}
	// Durdurma izlenmez.
	m.watch = nil
	nm, _ = m.Update(actionMsg{out: action.Outcome{Item: brew.items[0], Action: provider.Stop}})
	if len(nm.(Model).watch) != 0 {
		t.Error("stop izlenmemeli")
	}
}

func TestRestoreAbortsIfStateChangedSincePreview(t *testing.T) {
	f := runner.NewFake()
	f.Set("brew services stop caddy", "", 0)
	m, path := withState(t, func() Model { m, _ := newActionModel(t, f, false, true); return m }())

	st := &state.State{Version: state.Version}
	st.Record(state.Change{ID: "brew:caddy", Source: "brew", Name: "caddy", Action: provider.Start, Before: provider.Stopped})
	if err := st.Save(path); err != nil {
		t.Fatal(err)
	}

	m = press(t, m, "R") // önizlemeyi aç
	// Önizleme açıkken başka bir salter süreci state.json'a yeni kayıt eklemiş olsun.
	if _, err := state.Update(path, func(cur *state.State) error {
		cur.Record(state.Change{ID: "brew:mailpit", Source: "brew", Name: "mailpit", Action: provider.Start, Before: provider.Stopped})
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	m = press(t, m, "y")
	if len(f.Calls) != 0 {
		t.Fatalf("state değiştiyse hiçbir komut çalışmamalı: %v", f.Calls)
	}
	if !strings.Contains(plain(m), "state.json önizlemeden sonra değişti") {
		t.Errorf("uyarı bekleniyordu:\n%s", plain(m))
	}
	got, err := state.Load(path)
	if err != nil || len(got.Changes) != 2 {
		t.Errorf("dışarıdan eklenen kayıt korunmalı: %+v %v", got, err)
	}
}

func TestPortWarningsAccumulateAndSurviveNavigationUntilEsc(t *testing.T) {
	m, _, _ := newTestModel(t)
	nm, _ := m.Update(portMsg{name: "mailpit", warns: []string{"tüm ağ arayüzlerinde dinliyor (*:1025)"}})
	m = nm.(Model)
	nm, _ = m.Update(portMsg{name: "caddy", warns: []string{"tüm ağ arayüzlerinde dinliyor (*:443)"}})
	m = nm.(Model)

	// Yön tuşuyla gezinince iki uyarı da kaybolmamalı.
	m = press(t, m, "j", "k")
	out := plain(m)
	for _, want := range []string{
		"⚠ mailpit: tüm ağ arayüzlerinde dinliyor (*:1025)",
		"⚠ caddy: tüm ağ arayüzlerinde dinliyor (*:443)",
		"esc uyarıları temizle",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("%q görünmeli:\n%s", want, out)
		}
	}
	if lines := strings.Count(out, "\n") + 1; lines > m.height {
		t.Errorf("uyarılar ekran yüksekliğini aşmamalı: %d > %d", lines, m.height)
	}

	// esc uyarıları temizlemeli.
	m = press(t, m, "esc")
	if strings.Contains(plain(m), "⚠ mailpit") || strings.Contains(plain(m), "⚠ caddy") {
		t.Errorf("esc uyarıları temizlemeliydi:\n%s", plain(m))
	}
}
