package profile

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slymanmrcan/salter/internal/action"
	"github.com/slymanmrcan/salter/internal/config"
	"github.com/slymanmrcan/salter/internal/provider"
	"github.com/slymanmrcan/salter/internal/runner"
	"github.com/slymanmrcan/salter/internal/state"
)

func groups() []provider.Group {
	return []provider.Group{
		{Source: "orbstack", Items: []provider.Item{{ID: "orbstack", Name: "orbstack", Source: "orbstack", State: provider.Running}}},
		{Source: "brew", Items: []provider.Item{
			{ID: "brew:caddy", Name: "caddy", Source: "brew", State: provider.Running},
			{ID: "brew:mailpit", Name: "mailpit", Source: "brew", State: provider.Stopped},
			{ID: "brew:ollama", Name: "ollama", Source: "brew", State: provider.Stopped},
			{ID: "brew:pg", Name: "pg", Source: "brew", State: provider.Running, NeedsSudo: true},
		}},
		{Source: "launchd", Items: []provider.Item{
			{ID: "launchd:ollama", Name: "ollama", Label: "ollama", Source: "launchd", State: provider.Loaded},
			{ID: "launchd:com.apple.Finder", Name: "com.apple.Finder", Label: "com.apple.Finder", Source: "launchd", State: provider.Running, Protected: true},
		}},
		{Source: "apps", Items: []provider.Item{
			{ID: "apps:com.anthropic.claudefordesktop", Name: "Claude", Label: "com.anthropic.claudefordesktop", Source: "apps", State: provider.Running},
		}},
	}
}

func newExec(r runner.Runner, dry bool) *action.Executor {
	return action.New(r, dry, action.Self{}, []provider.Provider{
		&provider.OrbStack{}, &provider.Brew{}, &provider.Launchd{UID: 501, UserDir: "/nonexistent"}, &provider.Apps{},
	})
}

func TestResolve(t *testing.T) {
	g := groups()
	for target, want := range map[string]string{"caddy": "brew:caddy", "CADDY": "brew:caddy", "brew:caddy": "brew:caddy", "orbstack": "orbstack", "brew:ollama": "brew:ollama"} {
		if it, err := Resolve(g, target); err != nil || it.ID != want {
			t.Errorf("%s → %s %v", target, it.ID, err)
		}
	}
	if _, err := Resolve(g, "ollama"); !errors.Is(err, ErrAmbiguous) || !strings.Contains(err.Error(), "brew:ollama, launchd:ollama") {
		t.Errorf("belirsiz: %v", err)
	}
	if _, err := Resolve(g, "yok"); !errors.Is(err, ErrNotFound) {
		t.Errorf("yok: %v", err)
	}
}

func TestPreview(t *testing.T) {
	f := runner.NewFake()
	p := config.Profile{Name: "odak",
		Stop:  []string{"orbstack", "brew:ollama", "Itsycal", "pg", "com.apple.Finder", "Claude", "ollama"},
		Start: []string{"caddy", "mailpit"},
	}
	steps := Preview(groups(), p, newExec(f, false))
	got := map[string]Status{}
	for _, s := range steps {
		got[s.Action.Verb()+" "+s.Target] = s.Status
	}
	want := map[string]Status{
		"durdur orbstack":         Change,
		"durdur brew:ollama":      Already,
		"durdur Itsycal":          NotFound,
		"durdur pg":               Blocked, // sudo
		"durdur com.apple.Finder": Blocked,
		"durdur Claude":           Blocked,
		"durdur ollama":           Blocked, // belirsiz
		"başlat caddy":            Already,
		"başlat mailpit":          Change,
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %s, beklenen %s", k, got[k], v)
		}
	}
	if steps[0].Target != "orbstack" || steps[len(steps)-1].Target != "mailpit" {
		t.Error("önce stop, sonra start sırası")
	}
	if c := Counts(steps); c[Change] != 2 || c[Blocked] != 4 {
		t.Errorf("counts %v", c)
	}
	if len(f.Calls) != 0 {
		t.Errorf("önizleme komut çalıştırdı: %v", f.Calls)
	}
}

func TestApplyRecordsAndSkipsBlocked(t *testing.T) {
	f := runner.NewFake()
	f.Set("orbctl stop", "", 0)
	f.Results["brew services start mailpit"] = runner.Result{ExitCode: 1, Stderr: []byte("patladı")}
	exec := newExec(f, false)
	p := config.Profile{Name: "odak", Stop: []string{"orbstack", "com.apple.Finder", "Claude"}, Start: []string{"mailpit", "caddy"}}
	steps := Preview(groups(), p, exec)
	path := filepath.Join(t.TempDir(), "state.json")
	rec := &Recorder{State: &state.State{Version: state.Version}, Path: path}

	res, err := Apply(context.Background(), exec, "odak", steps, rec)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.Calls, "|") != "orbctl stop|brew services start mailpit" {
		t.Errorf("calls = %v (kilitli/zaten olanlar çalışmamalı)", f.Calls)
	}
	if len(res) != 2 || res[0].Err != nil || res[1].Err == nil {
		t.Errorf("sonuçlar: %+v", res)
	}
	st, err := state.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	// Yalnızca başarılı değişiklik kayıtlı; önceki durum doğru.
	if len(st.Changes) != 1 || st.Changes[0].ID != "orbstack" || st.Changes[0].Before != provider.Running ||
		st.Changes[0].Action != provider.Stop || st.Changes[0].Profile != "odak" {
		t.Errorf("state: %+v", st.Changes)
	}
}

func TestApplyDryRunWritesNothing(t *testing.T) {
	dry := &runner.DryRun{}
	exec := newExec(dry, true)
	steps := Preview(groups(), config.Profile{Name: "x", Stop: []string{"caddy"}}, exec)
	path := filepath.Join(t.TempDir(), "state.json")
	res, err := Apply(context.Background(), exec, "x", steps, &Recorder{State: &state.State{Version: state.Version}, Path: path})
	if err != nil || len(res) != 1 || len(dry.Calls) != 1 {
		t.Fatalf("res=%+v err=%v calls=%v", res, err, dry.Calls)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("dry-run state.json yazmamalı")
	}
}

func TestApplyStopsWhenStateUnwritable(t *testing.T) {
	f := runner.NewFake()
	f.Set("orbctl stop", "", 0)
	f.Set("brew services stop caddy", "", 0)
	exec := newExec(f, false)
	steps := Preview(groups(), config.Profile{Name: "x", Stop: []string{"orbstack", "caddy"}}, exec)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "dosya"), nil, 0o644)
	rec := &Recorder{State: &state.State{Version: state.Version}, Path: filepath.Join(dir, "dosya", "state.json")}
	_, err := Apply(context.Background(), exec, "x", steps, rec)
	if err == nil || !strings.Contains(err.Error(), "yarıda kesildi") {
		t.Errorf("err = %v", err)
	}
	if len(f.Calls) != 1 {
		t.Errorf("kayıt yazılamayınca devam etmemeli: %v", f.Calls)
	}
}

func TestPreviewDeduplicatesResolvedTargetsAndBlocksConflicts(t *testing.T) {
	f := runner.NewFake()
	exec := newExec(f, false)

	// Aynı öğeye çözülen iki stop hedefi tek komuta indirgenmeli.
	dup := Preview(groups(), config.Profile{Name: "dup", Stop: []string{"caddy", "brew:caddy"}}, exec)
	if len(dup) != 1 || dup[0].Status != Change || dup[0].Item.ID != "brew:caddy" {
		t.Fatalf("aynı hedef tekilleştirilmeli: %+v", dup)
	}

	// Farklı yazımlarla aynı öğe hem stop hem start ise ikisi de engellenmeli.
	conflict := Preview(groups(), config.Profile{Name: "c", Stop: []string{"caddy"}, Start: []string{"brew:caddy"}}, exec)
	if len(conflict) != 2 || conflict[0].Status != Blocked || conflict[1].Status != Blocked {
		t.Fatalf("çelişkili hedefler engellenmeli: %+v", conflict)
	}
	if Counts(conflict)[Change] != 0 {
		t.Errorf("çelişkili profilde değişecek adım olmamalı: %+v", conflict)
	}
}
