package tui

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/slymanmrcan/salter/internal/config"
	"github.com/slymanmrcan/salter/internal/provider"
	"github.com/slymanmrcan/salter/internal/runner"
	"github.com/slymanmrcan/salter/internal/state"
)

func withProfiles(t *testing.T, m Model) (Model, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "state.json")
	m.opt.StatePath = path
	m.opt.Profiles = []config.Profile{
		{Name: "dev", Description: "geliştirme", Start: []string{"mailpit", "caddy"}},
		{Name: "odak", Stop: []string{"caddy", "com.apple.Finder", "Claude", "yokboyle"}},
	}
	return m, path
}

func TestProfilePickPreviewApply(t *testing.T) {
	f := runner.NewFake()
	f.Set("brew services stop caddy", "", 0)
	m, _ := newActionModel(t, f, false, true)
	m, path := withProfiles(t, m)

	m = press(t, m, "p")
	if out := plain(m); !strings.Contains(out, "Profil seç") || !strings.Contains(out, "odak") {
		t.Fatalf("seçici:\n%s", out)
	}
	m = press(t, m, "j", "enter") // odak
	out := plain(m)
	for _, want := range []string{"Profil: odak", "$ brew services stop caddy", "korumalı", "Claude", "bulunamadı", "1 değişecek", "2 yapılamaz"} {
		if !strings.Contains(out, want) {
			t.Errorf("önizlemede %q yok:\n%s", want, out)
		}
	}
	if len(f.Calls) != 0 {
		t.Fatalf("önizleme komut çalıştırdı: %v", f.Calls)
	}
	m = press(t, m, "y")
	if strings.Join(f.Calls, "|") != "brew services stop caddy" {
		t.Errorf("calls = %v", f.Calls)
	}
	if !strings.Contains(plain(m), "profil odak: 1 ✓") {
		t.Errorf("özet:\n%s", plain(m))
	}
	st, err := state.Load(path)
	if err != nil || len(st.Changes) != 1 || st.Changes[0].ID != "brew:caddy" || st.Changes[0].Before != provider.Running {
		t.Errorf("state: %+v %v", st, err)
	}
}

func TestProfileCancelAndNothingToDo(t *testing.T) {
	f := runner.NewFake()
	m, path := withProfiles(t, func() Model { m, _ := newActionModel(t, f, false, true); return m }())
	m = press(t, m, "p", "j", "enter", "esc")
	if strings.Contains(plain(m), "Profil:") || !strings.Contains(plain(m), "vazgeçildi") {
		t.Errorf("vazgeçilmeli:\n%s", plain(m))
	}
	// dev: mailpit durmuş → değişecek, caddy çalışıyor → zaten öyle
	m = press(t, m, "p", "enter")
	if !strings.Contains(plain(m), "1 değişecek · 1 zaten öyle") {
		t.Errorf("dev önizleme:\n%s", plain(m))
	}
	m = press(t, m, "n")
	if strings.Contains(plain(m), "değişecek ·") {
		t.Errorf("n önizlemeyi kapatmadı:\n%s", plain(m))
	}
	if len(f.Calls) != 0 {
		t.Errorf("calls = %v", f.Calls)
	}
	if _, err := state.Load(path); err != nil {
		t.Error(err)
	}
}

func TestProfileDryRunTUI(t *testing.T) {
	dry := &runner.DryRun{}
	m, _ := newActionModel(t, dry, true, true)
	m, path := withProfiles(t, m)
	m = press(t, m, "p", "j", "enter")
	if !strings.Contains(plain(m), "DRY-RUN") {
		t.Error("önizlemede DRY-RUN")
	}
	m = press(t, m, "y")
	if !strings.Contains(plain(m), "[dry-run] profil odak") {
		t.Errorf("özet:\n%s", plain(m))
	}
	if st, _ := state.Load(path); len(st.Changes) != 0 {
		t.Error("dry-run state yazmamalı")
	}
}

func TestProfileKeyWithoutProfiles(t *testing.T) {
	m, _ := newActionModel(t, runner.NewFake(), false, true)
	m = press(t, m, "p")
	if !strings.Contains(plain(m), "config init") {
		t.Errorf("profil yok mesajı:\n%s", plain(m))
	}
}
