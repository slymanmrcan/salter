// Package action aç/kapa işlemlerinin geçtiği TEK kapıdır. Bir öğe için
// komut çalıştırmanın başka yolu yoktur: provider'lar yalnızca plan üretir,
// planı Executor kilit/koruma kontrolünden geçirip runner'a verir.
package action

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/slymanmrcan/salter/internal/provider"
	"github.com/slymanmrcan/salter/internal/runner"
)

type Executor struct {
	// R aç/kapa komutlarını çalıştırır: gerçek kullanımda runner.Exec,
	// --dry-run'da runner.DryRun. Listeleme bu runner'ı kullanmaz.
	R        runner.Runner
	DryRun   bool
	Self     Self
	planners map[string]provider.Planner
}

// New ps içindeki Planner olan provider'ları kaynak adına göre kaydeder.
func New(r runner.Runner, dryRun bool, self Self, ps []provider.Provider) *Executor {
	e := &Executor{R: r, DryRun: dryRun, Self: self, planners: map[string]provider.Planner{}}
	for _, p := range ps {
		if pl, ok := p.(provider.Planner); ok {
			e.planners[p.Name()] = pl
		}
	}
	return e
}

// Check öğenin değiştirilebilir olup olmadığını söyler. Kilitli bir öğe
// için ne plan üretilir ne de runner çağrılır.
func (e *Executor) Check(it provider.Item) error {
	if err := provider.CheckMutable(it); err != nil {
		return err
	}
	if r := e.Self.Reason(it); r != "" {
		return fmt.Errorf("%w: %s", provider.ErrLocked, r)
	}
	if _, ok := e.planners[it.Source]; !ok {
		return fmt.Errorf("%w: %s salt okunur", provider.ErrUnsupported, it.Source)
	}
	return nil
}

// Plan kontrolden geçen öğe için çalıştırılacak komutları döner (onay ekranı için).
func (e *Executor) Plan(it provider.Item, a provider.Action) (provider.Plan, error) {
	if err := e.Check(it); err != nil {
		if errors.Is(err, provider.ErrNeedsSudo) {
			err = e.sudoHint(it, a, err)
		}
		return provider.Plan{}, err
	}
	return e.planners[it.Source].Plan(it, a)
}

// sudoHint root gereken öğe için komutu kullanıcıya gösterir; çalıştırmaz.
func (e *Executor) sudoHint(it provider.Item, a provider.Action, err error) error {
	pl, ok := e.planners[it.Source]
	if !ok {
		return err
	}
	p, perr := pl.Plan(it, a)
	if perr != nil || len(p.Commands) == 0 {
		return err
	}
	var cmds []string
	for _, c := range p.Commands {
		cmds = append(cmds, "sudo "+c.String())
	}
	return fmt.Errorf("%w; elle çalıştırabilirsin: %s", err, strings.Join(cmds, " && "))
}

// Outcome bir aksiyonun sonucudur.
type Outcome struct {
	Item   provider.Item
	Action provider.Action
	Plan   provider.Plan
	Ran    []string // runner'a verilen komutlar (dry-run'da çalıştırılmadı)
	DryRun bool
}

func (o Outcome) Summary() string {
	if o.DryRun {
		return "[dry-run] çalıştırılmadı: " + strings.Join(o.Ran, " && ")
	}
	return fmt.Sprintf("%s: %s ✓", o.Item.Name, o.Action.Verb())
}

// Do planı kontrol eder ve komutları sırayla çalıştırır; ilk hatada durur.
func (e *Executor) Do(ctx context.Context, it provider.Item, a provider.Action) (Outcome, error) {
	out := Outcome{Item: it, Action: a, DryRun: e.DryRun}
	plan, err := e.Plan(it, a)
	if err != nil {
		return out, err
	}
	out.Plan = plan
	for _, c := range plan.Commands {
		out.Ran = append(out.Ran, c.String())
		res, err := e.R.Run(ctx, c.Name, c.Args...)
		if err != nil {
			return out, fmt.Errorf("%s: %w", c, err)
		}
		if res.ExitCode != 0 {
			msg := firstLine(res.Stderr)
			if msg == "" {
				msg = firstLine(res.Stdout)
			}
			return out, fmt.Errorf("%s: çıkış %d: %s", c, res.ExitCode, msg)
		}
	}
	return out, nil
}

func firstLine(b []byte) string {
	s := strings.TrimSpace(string(b))
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}
