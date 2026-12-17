package profile

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/slymanmrcan/salter/internal/action"
	"github.com/slymanmrcan/salter/internal/provider"
	"github.com/slymanmrcan/salter/internal/state"
)

// wasOn önceki durumun "açık" sayılıp sayılmadığını söyler.
func wasOn(s provider.State) (bool, error) {
	switch s {
	case provider.Running, provider.Loaded, provider.Failed, provider.Enabled:
		return true, nil
	case provider.Stopped, provider.Disabled:
		return false, nil
	}
	return false, fmt.Errorf("önceki durum bilinmiyor (%s)", s)
}

// ErrStateChanged restore onayı beklenirken state.json başka bir oturum
// tarafından değiştirildiğinde döner; hiçbir komut çalıştırılmaz.
var ErrStateChanged = errors.New("state.json önizlemeden sonra değişti; yeniden önizle")

// appsGroupOK uygulamalar listesinin sağlıklı okunup okunmadığını söyler.
// Listeleme başarısızsa uygulamanın kapalı olduğu varsayılıp açma planlanmaz.
func appsGroupOK(groups []provider.Group) (bool, string) {
	for _, g := range groups {
		if g.Source != provider.SourceApps {
			continue
		}
		if g.Err != "" {
			return false, "apps listesi okunamadı: " + g.Err
		}
		if !g.Available && len(g.Items) == 0 {
			return false, "apps kaynağı kullanılamıyor"
		}
		return true, ""
	}
	return false, "apps listesi okunamadı"
}

// RestorePreview state.json'daki her kayıt için öğeyi salter dokunmadan
// önceki durumuna döndürecek adımı hesaplar; hiçbir şey çalıştırmaz.
func RestorePreview(groups []provider.Group, st *state.State, exec *action.Executor) []Step {
	appsOK, appsErr := appsGroupOK(groups)
	var steps []Step
	for _, c := range st.Changes {
		rec := c
		s := Step{Target: c.ID, Recorded: &rec}
		on, err := wasOn(c.Before)
		if err != nil {
			s.Status, s.Reason = Blocked, err.Error()
			steps = append(steps, s)
			continue
		}
		s.Action = provider.Stop
		if on {
			s.Action = provider.Start
		}
		it, err := Resolve(groups, c.ID)
		switch {
		case err == nil:
			steps = append(steps, classify(s, it, exec))
		case errors.Is(err, ErrNotFound) && c.Source == provider.SourceApps && !appsOK:
			s.Status, s.Reason = Blocked, appsErr
			s.Item = provider.Item{ID: c.ID, Name: c.Name, Source: c.Source, Label: c.Label}
			steps = append(steps, s)
		case errors.Is(err, ErrNotFound) && c.Source == provider.SourceApps && on && c.Label != "":
			// Kapatılmış uygulama listede görünmez: kayıttaki bundle id ile aç.
			it = provider.Item{ID: c.ID, Name: c.Name, Source: c.Source, Label: c.Label, State: provider.Stopped}
			steps = append(steps, classify(s, it, exec))
		case errors.Is(err, ErrNotFound) && c.Source == provider.SourceApps && !on:
			s.Status, s.Reason = Already, "çalışmıyor"
			s.Item = provider.Item{ID: c.ID, Name: c.Name, Source: c.Source}
			steps = append(steps, s)
		default:
			s.Status, s.Reason = NotFound, err.Error()
			steps = append(steps, s)
		}
	}
	return steps
}

// ApplyRestore önce kilit altında state'in önizlemeden beri değişmediğini
// doğrulayıp arşivler, sonra adımları uygular. Geri dönen (ya da zaten eski
// halinde olan) öğeler yalnızca diskteki kayıt önizlenenle hâlâ aynıysa
// state'ten silinir; kalanlar bir sonraki restore için durur. Tümü dönünce
// state.json silinir.
func ApplyRestore(ctx context.Context, exec *action.Executor, steps []Step, st *state.State, path string) ([]Result, string, error) {
	var archive string
	if !exec.DryRun {
		err := state.WithLock(path, func() error {
			disk, err := state.Load(path)
			if err != nil {
				return err
			}
			if !st.Equal(disk) {
				return ErrStateChanged
			}
			var aerr error
			archive, aerr = disk.Archive(path, time.Now())
			return aerr
		})
		if err != nil {
			if errors.Is(err, ErrStateChanged) {
				return nil, "", err
			}
			return nil, "", fmt.Errorf("state arşivlenemedi, restore başlamadı: %w", err)
		}
	}
	var results []Result
	for _, s := range steps {
		switch s.Status {
		case Already:
		case Change:
			out, err := exec.Do(ctx, s.Item, s.Action)
			results = append(results, Result{Step: s, Out: out, Err: err})
			if err != nil {
				continue
			}
		default:
			continue
		}
		if exec.DryRun {
			continue
		}
		updated, err := state.Update(path, func(cur *state.State) error {
			if s.Recorded != nil {
				cur.RemoveIfMatch(*s.Recorded)
			} else {
				cur.Remove(s.Target)
			}
			return nil
		})
		if err != nil {
			return results, archive, fmt.Errorf("state.json güncellenemedi, restore yarıda kesildi: %w", err)
		}
		*st = *updated
	}
	return results, archive, nil
}
