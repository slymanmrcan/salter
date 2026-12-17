package profile

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/slymanmrcan/salter/internal/provider"
	"github.com/slymanmrcan/salter/internal/runner"
	"github.com/slymanmrcan/salter/internal/state"
)

// Şu anki liste groups(): orbstack çalışıyor, caddy çalışıyor, mailpit durmuş.
// State: salter önceki profilde bunları değiştirmiş gibi.
func restoreState() *state.State {
	st := &state.State{Version: state.Version}
	for _, c := range []state.Change{
		{ID: "brew:mailpit", Source: "brew", Name: "mailpit", Action: provider.Stop, Before: provider.Running},   // geri başlat
		{ID: "brew:caddy", Source: "brew", Name: "caddy", Action: provider.Start, Before: provider.Stopped},      // geri durdur
		{ID: "orbstack", Source: "orbstack", Name: "orbstack", Action: provider.Start, Before: provider.Running}, // zaten öyle
		{ID: "apps:com.x.Itsy", Source: "apps", Name: "Itsy", Label: "com.x.Itsy", Action: provider.Stop, Before: provider.Running},
		{ID: "apps:com.x.Gone", Source: "apps", Name: "Gone", Label: "com.x.Gone", Action: provider.Start, Before: provider.Stopped},
		{ID: "brew:silindi", Source: "brew", Name: "silindi", Action: provider.Stop, Before: provider.Running},
		{ID: "launchd:com.apple.Finder", Source: "launchd", Name: "com.apple.Finder", Action: provider.Start, Before: provider.Stopped}, // durdurmak gerekir → korumalı
		{ID: "brew:tuhaf", Source: "brew", Name: "tuhaf", Action: provider.Stop, Before: provider.Unknown},
	} {
		st.Record(c)
	}
	return st
}

func TestRestorePreview(t *testing.T) {
	f := runner.NewFake()
	steps := RestorePreview(groups(), restoreState(), newExec(f, false))
	got := map[string]Step{}
	for _, s := range steps {
		got[s.Target] = s
	}
	want := map[string]struct {
		st  Status
		cmd string
	}{
		"brew:mailpit":             {Change, "brew services start mailpit"},
		"brew:caddy":               {Change, "brew services stop caddy"},
		"orbstack":                 {Already, ""},
		"apps:com.x.Itsy":          {Change, "open -g -b com.x.Itsy"},
		"apps:com.x.Gone":          {Already, ""},
		"brew:silindi":             {NotFound, ""},
		"launchd:com.apple.Finder": {Blocked, ""},
		"brew:tuhaf":               {Blocked, ""},
	}
	for id, w := range want {
		s := got[id]
		if s.Status != w.st || (w.cmd != "" && cmds(s.Plan) != w.cmd) {
			t.Errorf("%s: %s %q, beklenen %s %q (%s)", id, s.Status, cmds(s.Plan), w.st, w.cmd, s.Reason)
		}
	}
	if len(f.Calls) != 0 {
		t.Errorf("önizleme komut çalıştırdı: %v", f.Calls)
	}
}

func cmds(p provider.Plan) string {
	var s []string
	for _, c := range p.Commands {
		s = append(s, c.String())
	}
	return strings.Join(s, " && ")
}

func TestApplyRestore(t *testing.T) {
	f := runner.NewFake()
	f.Set("brew services start mailpit", "", 0)
	f.Set("open -g -b com.x.Itsy", "", 0)
	f.Results["brew services stop caddy"] = runner.Result{ExitCode: 1, Stderr: []byte("olmadı")}
	exec := newExec(f, false)
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	st := restoreState()
	st.Save(path)

	steps := RestorePreview(groups(), st, exec)
	res, archive, err := ApplyRestore(context.Background(), exec, steps, st, path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.Calls, "|") != "brew services start mailpit|brew services stop caddy|open -g -b com.x.Itsy" {
		t.Errorf("calls = %v", f.Calls)
	}
	if len(res) != 3 {
		t.Errorf("sonuçlar: %+v", res)
	}
	// Arşiv tüm orijinal kayıtları içermeli.
	a, err := state.Load(archive)
	if err != nil || len(a.Changes) != 8 {
		t.Errorf("arşiv: %v %v", a, err)
	}
	// Kalanlar: başarısız (caddy), bulunamadı, korumalı, bilinmeyen.
	left, _ := state.Load(path)
	var ids []string
	for _, c := range left.Changes {
		ids = append(ids, c.ID)
	}
	if strings.Join(ids, ",") != "brew:caddy,brew:silindi,launchd:com.apple.Finder,brew:tuhaf" {
		t.Errorf("kalanlar: %v", ids)
	}
}

func TestApplyRestoreAllDoneRemovesFile(t *testing.T) {
	f := runner.NewFake()
	f.Set("brew services start mailpit", "", 0)
	exec := newExec(f, false)
	path := filepath.Join(t.TempDir(), "state.json")
	st := &state.State{Version: state.Version}
	st.Record(state.Change{ID: "brew:mailpit", Source: "brew", Name: "mailpit", Before: provider.Running})
	st.Record(state.Change{ID: "orbstack", Source: "orbstack", Before: provider.Running})
	st.Save(path)
	if _, _, err := ApplyRestore(context.Background(), exec, RestorePreview(groups(), st, exec), st, path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("her şey dönünce state.json silinmeli")
	}
	ents, _ := os.ReadDir(filepath.Dir(path))
	if len(ents) != 1 || !strings.HasPrefix(ents[0].Name(), "state-") {
		t.Errorf("yalnızca arşiv kalmalı: %v", ents)
	}
}

func TestApplyRestoreDryRun(t *testing.T) {
	dry := &runner.DryRun{}
	exec := newExec(dry, true)
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	st := restoreState()
	st.Save(path)
	before, _ := os.ReadFile(path)
	_, archive, err := ApplyRestore(context.Background(), exec, RestorePreview(groups(), st, exec), st, path)
	if err != nil || archive != "" {
		t.Fatalf("err=%v archive=%q", err, archive)
	}
	after, _ := os.ReadFile(path)
	ents, _ := os.ReadDir(dir)
	if string(before) != string(after) || len(ents) != 1 {
		t.Error("dry-run state'e dokunmamalı, arşiv yazmamalı")
	}
	if len(dry.Calls) != 3 {
		t.Errorf("dry calls = %v", dry.Calls)
	}
}

func TestApplyRestoreAbortsIfStateChangedUnderLock(t *testing.T) {
	f := runner.NewFake()
	exec := newExec(f, false)
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")

	// Oturum 1: caddy zaten açık (Before: Running) olarak restore önizler.
	t1 := time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC)
	st1 := &state.State{Version: state.Version}
	st1.Record(state.Change{ID: "brew:caddy", Source: "brew", Name: "caddy", Action: provider.Start, Before: provider.Running, At: t1})
	if err := st1.Save(path); err != nil {
		t.Fatal(err)
	}
	steps := RestorePreview(groups(), st1, exec)
	if len(steps) != 1 || steps[0].Status != Already {
		t.Fatalf("önizleme Already olmalı: %+v", steps)
	}

	// Oturum 1 onay beklerken Oturum 2 caddy'yi durdurur ve state.json'ı günceller.
	t2 := t1.Add(5 * time.Second)
	if _, err := state.Update(path, func(cur *state.State) error {
		cur.Record(state.Change{ID: "brew:caddy", Source: "brew", Name: "caddy", Action: provider.Stop, Before: provider.Running, At: t2})
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Oturum 1 onay verince eski önizleme reddedilmeli ve Oturum 2'nin kaydı silinmemeli.
	_, archive, err := ApplyRestore(context.Background(), exec, steps, st1, path)
	if !errors.Is(err, ErrStateChanged) {
		t.Fatalf("ErrStateChanged bekleniyordu, gelen: %v", err)
	}
	if archive != "" || len(f.Calls) != 0 {
		t.Errorf("arşiv=%q calls=%v (hiçbir şey yapılmamalı)", archive, f.Calls)
	}
	got, err := state.Load(path)
	if err != nil || len(got.Changes) != 1 || got.Changes[0].Action != provider.Stop || !got.Changes[0].At.Equal(t2) {
		t.Errorf("oturum 2 kaydı aktif state.json'da korunmalı: %+v %v", got, err)
	}
}

func TestRestorePreviewBlocksAppsWhenAppsGroupFailed(t *testing.T) {
	f := runner.NewFake()
	exec := newExec(f, false)

	st := &state.State{Version: state.Version}
	st.Record(state.Change{ID: "apps:com.x.Itsy", Source: "apps", Name: "Itsy", Label: "com.x.Itsy", Action: provider.Stop, Before: provider.Running})
	st.Record(state.Change{ID: "apps:com.x.Gone", Source: "apps", Name: "Gone", Label: "com.x.Gone", Action: provider.Start, Before: provider.Stopped})

	for name, gs := range map[string][]provider.Group{
		"hata":           {{Source: provider.SourceApps, Available: true, Err: "lsappinfo patladı"}},
		"kullanılamıyor": {{Source: provider.SourceApps, Available: false}},
		"eksik":          {{Source: provider.SourceBrew, Available: true}},
	} {
		steps := RestorePreview(gs, st, exec)
		if len(steps) != 2 {
			t.Fatalf("%s: %+v", name, steps)
		}
		for _, s := range steps {
			if s.Status != Blocked {
				t.Errorf("%s/%s: apps okunamayınca Blocked olmalı, gelen: %s (%s)", name, s.Target, s.Status, s.Reason)
			}
		}
	}
}
