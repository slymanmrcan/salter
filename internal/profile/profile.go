// Package profile bir profili mevcut listeye karşı çözer, önizler ve uygular.
// Uygulama yalnızca action.Executor üzerinden yapılır; kilitli öğeler
// önizlemede "yapılamaz" olarak görünür ve hiç çalıştırılmaz.
package profile

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/slymanmrcan/salter/internal/action"
	"github.com/slymanmrcan/salter/internal/config"
	"github.com/slymanmrcan/salter/internal/provider"
	"github.com/slymanmrcan/salter/internal/state"
)

var (
	ErrNotFound  = errors.New("bulunamadı")
	ErrAmbiguous = errors.New("belirsiz")
)

// Resolve hedefi tek bir öğeye çevirir: önce tam id, sonra ad (büyük/küçük
// harf duyarsız). Ad birden fazla öğeyle eşleşirse tam id istenir.
func Resolve(groups []provider.Group, target string) (provider.Item, error) {
	var byName []provider.Item
	for _, g := range groups {
		for _, it := range g.Items {
			if it.ID == target {
				return it, nil
			}
			if strings.EqualFold(it.Name, target) {
				byName = append(byName, it)
			}
		}
	}
	switch len(byName) {
	case 0:
		return provider.Item{}, ErrNotFound
	case 1:
		return byName[0], nil
	}
	var ids []string
	for _, it := range byName {
		ids = append(ids, it.ID)
	}
	slices.Sort(ids)
	return provider.Item{}, fmt.Errorf("%w: tam id yaz (%s)", ErrAmbiguous, strings.Join(ids, ", "))
}

type Status string

const (
	Change   Status = "değişecek"
	Already  Status = "zaten öyle"
	NotFound Status = "bulunamadı"
	Blocked  Status = "yapılamaz"
)

// Step profildeki tek bir hedefin önizlemesidir.
type Step struct {
	Target   string
	Action   provider.Action // istenen: Start ya da Stop
	Item     provider.Item   // NotFound/belirsizde boş
	Status   Status
	Plan     provider.Plan
	Reason   string
	Recorded *state.Change // restore önizlemesinde kaynak state kaydı (kilit altında eşleşme doğrulaması için)
}

// Preview hiçbir şey çalıştırmadan ne olacağını hesaplar. Önce stop, sonra start.
// Farklı yazımlarla aynı öğeye çözülen hedefler (ör. caddy ve brew:caddy)
// aynı aksiyondaysa tekilleştirilir, zıt aksiyonlardaysa ikisi de engellenir.
func Preview(groups []provider.Group, p config.Profile, exec *action.Executor) []Step {
	var steps []Step
	seen := map[string]provider.Action{}
	add := func(target string, a provider.Action) {
		s := step(groups, target, a, exec)
		if s.Item.ID != "" {
			if prev, ok := seen[s.Item.ID]; ok {
				if prev == a {
					return
				}
				s.Status = Blocked
				s.Plan = provider.Plan{}
				s.Reason = fmt.Sprintf("çelişkili hedef: %s hem durdur hem başlat listesinde", s.Item.ID)
				for i := range steps {
					if steps[i].Item.ID == s.Item.ID {
						steps[i].Status = Blocked
						steps[i].Plan = provider.Plan{}
						steps[i].Reason = s.Reason
					}
				}
			} else {
				seen[s.Item.ID] = a
			}
		}
		steps = append(steps, s)
	}
	for _, t := range p.Stop {
		add(t, provider.Stop)
	}
	for _, t := range p.Start {
		add(t, provider.Start)
	}
	return steps
}

func step(groups []provider.Group, target string, a provider.Action, exec *action.Executor) Step {
	s := Step{Target: target, Action: a}
	it, err := Resolve(groups, target)
	if err != nil {
		s.Status, s.Reason = NotFound, err.Error()
		if errors.Is(err, ErrAmbiguous) {
			s.Status = Blocked
		} else if a == provider.Stop {
			s.Reason = "listede yok (çalışmıyor olabilir)"
		}
		return s
	}
	return classify(s, it, exec)
}

// classify çözülmüş öğe için adımın durumunu (ve gerekiyorsa planını) belirler.
func classify(s Step, it provider.Item, exec *action.Executor) Step {
	s.Item = it
	toggle, err := provider.Toggle(it)
	if err != nil {
		s.Status, s.Reason = Blocked, err.Error()
		return s
	}
	if toggle != s.Action { // açılması istenen zaten açık, kapatılması istenen zaten kapalı
		s.Status, s.Reason = Already, string(it.State)
		return s
	}
	plan, err := exec.Plan(it, s.Action)
	if err != nil {
		s.Status, s.Reason = Blocked, err.Error()
		return s
	}
	s.Status, s.Plan = Change, plan
	return s
}

// Counts önizlemenin özetidir.
func Counts(steps []Step) map[Status]int {
	c := map[Status]int{}
	for _, s := range steps {
		c[s.Status]++
	}
	return c
}

// Result uygulanan bir adımın sonucudur.
type Result struct {
	Step Step
	Out  action.Outcome
	Err  error
}

// Recorder başarılı her değişikliği öncesi-durumuyla kaydeder (dry-run'da nil).
// State işlemden ÖNCE okunur: dosya bozuksa hiçbir şey çalıştırılmaz.
type Recorder struct {
	State *state.State
	Path  string
}

// Tracked aksiyonun restore için kaydedilip kaydedilmediğini söyler. Yalnızca
// start/stop: disable/enable bilinçli, kalıcı bir değişikliktir ve restore'un
// start/stop mantığıyla geri alınamaz.
func Tracked(a provider.Action) bool { return a == provider.Start || a == provider.Stop }

// Note it'in a'dan önceki durumunu kaydeder ve hemen diske yazar. prof boşsa
// değişiklik elle (space / salter start|stop) yapılmıştır. Kaydedilmeyen
// aksiyonlarda ya da nil Recorder'da hiçbir şey yapmaz.
// Dosya kilit altında yeniden okunup güncellenir; başka bir salter sürecinin
// aynı anda eklediği kayıtlar ezilmez.
func (r *Recorder) Note(it provider.Item, a provider.Action, prof string) error {
	if r == nil || !Tracked(a) {
		return nil
	}
	ch := state.Change{
		ID: it.ID, Source: it.Source, Name: it.Name, Label: it.Label,
		Action: a, Before: it.State, Profile: prof, At: time.Now(),
	}
	st, err := state.Update(r.Path, func(cur *state.State) error {
		cur.Record(ch)
		return nil
	})
	if err != nil {
		return err
	}
	r.State = st
	return nil
}

// LoadRecorder dry-run değilse state'i okuyup bir Recorder döner.
func LoadRecorder(path string, dryRun bool) (*Recorder, error) {
	if dryRun || path == "" {
		return nil, nil
	}
	st, err := state.Load(path)
	if err != nil {
		return nil, err
	}
	return &Recorder{State: st, Path: path}, nil
}

// Apply yalnızca "değişecek" adımları sırayla uygular. Bir adımın hatası
// diğerlerini durdurmaz. Başarılı her adım hemen state.json'a yazılır;
// kayıt yazılamazsa (restore bilgisi kaybolmasın diye) uygulama durur.
func Apply(ctx context.Context, exec *action.Executor, name string, steps []Step, rec *Recorder) ([]Result, error) {
	var results []Result
	for _, s := range steps {
		if s.Status != Change {
			continue
		}
		out, err := exec.Do(ctx, s.Item, s.Action)
		results = append(results, Result{Step: s, Out: out, Err: err})
		if err != nil || exec.DryRun {
			continue
		}
		if err := rec.Note(s.Item, s.Action, name); err != nil {
			return results, fmt.Errorf("state.json yazılamadı, profil yarıda kesildi: %w", err)
		}
	}
	return results, nil
}
