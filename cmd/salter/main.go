package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/slymanmrcan/salter/internal/action"
	"github.com/slymanmrcan/salter/internal/config"
	"github.com/slymanmrcan/salter/internal/metrics"
	"github.com/slymanmrcan/salter/internal/netcheck"
	"github.com/slymanmrcan/salter/internal/profile"
	"github.com/slymanmrcan/salter/internal/provider"
	"github.com/slymanmrcan/salter/internal/runner"
	"github.com/slymanmrcan/salter/internal/state"
	"github.com/slymanmrcan/salter/internal/tui"
)

const usage = `salter — arka planda çalışanları gör, aç/kapa

Kullanım:
  salter                                 TUI (tuşlar için içinde ?)
  salter list [--json] [--all] [--login-items] [--source <ad>] [--sample <süre>]
      --all            korumalı com.apple.* öğeleri de göster
      --login-items    Giriş Öğeleri'ni de oku (sfltool, yavaş: 10-30 sn)
      --source <ad>    yalnızca seçili kaynaklar (virgüllü: apps,brew,launchd,orbstack,login-items)
      --sample <süre>  CPU örnekleme bekleme süresi (varsayılan 700ms; 0s anında döner)
  salter start|stop <id> [--yes] [--json]
  salter disable|enable <id> [--yes] [--json]   launchd ajanını kalıcı kapat/aç
      <id>             salter list'teki kaynak:ad, ör. brew:mailpit
  salter profile list
  salter profile apply <ad> [--yes]      önce önizleme, sonra onay
  salter restore [--yes]                 salter'ın değiştirdiklerini (start/stop, profil) eski haline döndür
  salter config init                     örnek config yaz (dosya varsa dokunmaz)
  salter help

Seçenekler (argümanların herhangi bir yerinde):
  --dry-run   hiçbir komutu çalıştırma, sadece ne yapılacağını göster (her komutta)
  --yes       onay sorma; değiştiren komutlarda (config: confirm: false)

Korumalı (com.apple.*), sudo gerektiren ve salt okunur öğelere, Claude'a ve
salter'ın çalıştığı terminale salter hiçbir zaman dokunmaz.

Config: $XDG_CONFIG_HOME/salter/config.yaml (yoksa ~/.config/salter/config.yaml)
State:  $XDG_STATE_HOME/salter/state.json   (yoksa ~/.local/state/salter/state.json)
`

// stripGlobal --dry-run'ı argümanların neresinde olursa olsun ayıklar.
func stripGlobal(args []string) (rest []string, dryRun bool) {
	for _, a := range args {
		if a == "--dry-run" || a == "-dry-run" {
			dryRun = true
			continue
		}
		rest = append(rest, a)
	}
	return rest, dryRun
}

func main() {
	os.Exit(exitCode(run(os.Args[1:]), os.Stdout, os.Stderr))
}

// exitCode hatayı yazar ve çıkış kodunu seçer: 0 başarı/yardım, 2 kullanım
// hatası, 1 diğer hatalar.
func exitCode(err error, stdout, stderr io.Writer) int {
	var ue usageError
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errHelp):
		fmt.Fprint(stdout, usage)
		return 0
	case errors.As(err, &ue):
		fmt.Fprintf(stderr, "hata: %s\nyardım için: salter help\n", ue.msg)
		return 2
	}
	fmt.Fprintln(stderr, "hata:", err)
	return 1
}

// usageError yanlış kullanımdır (eksik/fazla argüman, bilinmeyen seçenek).
type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func usagef(format string, a ...any) error { return usageError{fmt.Sprintf(format, a...)} }

// errHelp -h/--help istendiğinde döner; genel yardım yazdırılır.
var errHelp = errors.New("yardım")

// newFlags flag paketinin İngilizce çıktısını kapatır; hatalar flagError ile çevrilir.
func newFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

func flagError(err error) error {
	if errors.Is(err, flag.ErrHelp) {
		return errHelp
	}
	msg := err.Error()
	if rest, ok := strings.CutPrefix(msg, "flag provided but not defined: "); ok {
		return usagef("bilinmeyen seçenek %s", rest)
	}
	return usagef("geçersiz seçenek: %s", msg)
}

func run(argv []string) error {
	args, dryRun := stripGlobal(argv)
	if len(args) < 1 {
		return runTUI(dryRun)
	}
	switch args[0] {
	case "list":
		return cmdList(args[1:], os.Stdout)
	case "profile":
		return cmdProfile(args[1:], dryRun, os.Stdin, os.Stdout)
	case "restore":
		return cmdRestore(args[1:], dryRun, os.Stdin, os.Stdout)
	case "config":
		return cmdConfig(args[1:], dryRun, os.Stdout)
	case "start", "stop", "disable", "enable":
		a, _ := provider.ParseAction(args[0])
		return cmdAction(a, args[1:], dryRun, os.Stdin, os.Stdout)
	case "-h", "--help", "help":
		return errHelp
	}
	if strings.HasPrefix(args[0], "-") {
		return usagef("bilinmeyen seçenek %s", args[0])
	}
	return usagef("bilinmeyen komut %q", args[0])
}

// newExecutor aç/kapa için tek kapıyı kurar. Listeleme her zaman gerçek
// (salt okunur) runner'la yapılır; dry-run yalnızca aksiyon runner'ını değiştirir.
func newExecutor(dryRun bool, ps []provider.Provider) *action.Executor {
	var r runner.Runner = runner.Exec{}
	if dryRun {
		r = &runner.DryRun{}
	}
	return action.New(r, dryRun, action.DetectSelf(), ps)
}

func runTUI(dryRun bool) error {
	cfg, err := config.Load(config.Path())
	if err != nil {
		return err
	}
	all := provider.Default(runner.Exec{})
	var fast []provider.Provider
	var slow provider.Provider
	for _, p := range all {
		if p.Name() == provider.SourceBTM {
			slow = p
			continue
		}
		fast = append(fast, p)
	}
	s := metrics.NewSampler()
	m := tui.New(tui.Options{
		Fast:          fast,
		Slow:          slow,
		Sampler:       s,
		Refresh:       cfg.RefreshInterval,
		SlowRefresh:   cfg.LoginItemsInterval,
		SystemMetrics: s.System,
		Exec:          newExecutor(dryRun, all),
		Confirm:       cfg.Confirm,
		Profiles:      cfg.ProfileList(),
		StatePath:     state.Path(),
		Ports: func(ctx context.Context, pid int) ([]string, error) {
			return netcheck.Check(ctx, runner.Exec{}, pid)
		},
	})
	_, err = tea.NewProgram(m).Run()
	return err
}

// verifyDelay aksiyon sonrası yeni durumu okumadan önce beklenen süredir (testte 0).
var verifyDelay = time.Second

type actionResult struct {
	ID       string          `json:"id"`
	Name     string          `json:"name,omitempty"`
	Action   provider.Action `json:"action"`
	DryRun   bool            `json:"dry_run,omitempty"`
	Status   string          `json:"status"` // "stopped", "still_running", "changed", "unverified", "dry_run", "error"
	NowState provider.State  `json:"now_state,omitempty"`
	Commands []string        `json:"commands,omitempty"`
	Warn     string          `json:"warn,omitempty"`
	Recorded bool            `json:"recorded,omitempty"`
	Ports    []string        `json:"ports,omitempty"`
	Error    string          `json:"error,omitempty"`
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func cmdAction(a provider.Action, args []string, dryRun bool, in io.Reader, w io.Writer) error {
	return runAction(a, args, dryRun, in, w, collectActionableFor)
}

func runAction(
	a provider.Action,
	args []string,
	dryRun bool,
	in io.Reader,
	w io.Writer,
	collect func(dryRun bool, id string) ([]provider.Provider, *action.Executor, []provider.Group),
) error {
	fs := newFlags(string(a))
	yes := fs.Bool("yes", false, "onay sorma")
	asJSON := fs.Bool("json", false, "JSON çıktı")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usagef("kullanım: salter %s <id> [--yes] [--dry-run] [--json]", a)
	}
	id := pos[0]
	res := actionResult{ID: id, Action: a, DryRun: dryRun}
	fail := func(err error) error {
		if *asJSON {
			res.Status = "error"
			res.Error = err.Error()
			_ = writeJSON(w, res)
		}
		return err
	}

	cfg, err := config.Load(config.Path())
	if err != nil {
		return fail(err)
	}

	ps, exec, groups := collect(dryRun, id)
	it, err := findItem(groups, id)
	if err != nil {
		return fail(err)
	}
	res.ID, res.Name = it.ID, it.Name

	plan, err := exec.Plan(it, a)
	if err != nil {
		return fail(fmt.Errorf("%s: %w", it.ID, err))
	}
	res.Warn = plan.Warn
	for _, c := range plan.Commands {
		res.Commands = append(res.Commands, c.String())
	}
	if !*asJSON {
		fmt.Fprintf(w, "%s  (%s) → %s\n", it.ID, it.State, a.Verb())
		for _, c := range plan.Commands {
			fmt.Fprintf(w, "  $ %s\n", c)
		}
		if plan.Warn != "" {
			fmt.Fprintf(w, "  ⚠ %s\n", plan.Warn)
		}
	}
	if !dryRun && cfg.Confirm && !*yes {
		if *asJSON {
			return fail(errors.New("onay gerekli (--yes kullan veya config'te confirm: false yap)"))
		}
		if !ask(in, w, "Devam edilsin mi? [e/H] ") {
			fmt.Fprintln(w, "vazgeçildi")
			return nil
		}
	}

	// State işlemden önce okunur: bozuksa hiçbir şey çalışmaz.
	var rec *profile.Recorder
	if profile.Tracked(a) {
		if rec, err = profile.LoadRecorder(state.Path(), dryRun); err != nil {
			return fail(fmt.Errorf("state.json okunamadı, işlem yapılmadı: %w", err))
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	out, err := exec.Do(ctx, it, a)
	if err != nil {
		return fail(err)
	}
	if dryRun {
		if *asJSON {
			res.Status = "dry_run"
			return writeJSON(w, res)
		}
		fmt.Fprintln(w, out.Summary())
		return nil
	}
	if !*asJSON {
		fmt.Fprintln(w, out.Summary())
	}
	if err := rec.Note(it, a, ""); err != nil {
		return fail(fmt.Errorf("işlem yapıldı ama state.json'a yazılamadı, restore bunu geri alamaz: %w", err))
	}
	res.Recorded = rec != nil
	if rec != nil && !*asJSON {
		fmt.Fprintf(w, "önceki durum (%s) kaydedildi; salter restore ile geri alınır\n", it.State)
	}
	// Sonucu doğrula: sağlayıcıyı yeniden oku.
	if verifyDelay > 0 {
		time.Sleep(verifyDelay)
	}
	res.Status = "changed"
	for _, p := range ps {
		if p.Name() != it.Source {
			continue
		}
		g := provider.Collect(ctx, []provider.Provider{p})
		if len(g) > 0 && (g[0].Err != "" || !g[0].Available) {
			errMsg := g[0].Err
			if errMsg == "" {
				errMsg = g[0].Source + " kullanılamıyor"
			}
			res.Status = "unverified"
			res.Error = errMsg
			if !*asJSON {
				fmt.Fprintf(w, "şimdi: doğrulanamadı (%s)\n", errMsg)
			}
			continue
		}
		if now, err := findItem(g, it.ID); err == nil {
			res.NowState = now.State
			if it.Source == provider.SourceApps && a == provider.Stop {
				res.Status = "still_running"
			} else if a == provider.Stop && now.State == provider.Stopped {
				res.Status = "stopped"
			}
			if !*asJSON {
				fmt.Fprintf(w, "şimdi: %s %s  %s\n", symbol(now.State), now.State, now.Note)
			}
			if a == provider.Start {
				if *asJSON {
					if now.PID > 0 {
						if warns, err := netcheck.Check(ctx, runner.Exec{}, now.PID); err == nil {
							res.Ports = warns
						}
					}
				} else {
					printPortWarnings(ctx, w, g, []provider.Item{now})
				}
			}
		} else if it.Source == provider.SourceApps && a == provider.Stop {
			res.Status = "stopped"
			if !*asJSON {
				fmt.Fprintln(w, "şimdi: kapandı (artık çalışmıyor)")
			}
		} else {
			res.Status = "unverified"
			if !*asJSON {
				fmt.Fprintf(w, "şimdi: listede yok (%v)\n", err)
			}
		}
	}
	if *asJSON {
		return writeJSON(w, res)
	}
	return nil
}

// sourcePrefix id'nin açık kaynak önekini döner (ör. "apps:..." → "apps").
func sourcePrefix(id string) string {
	if id == provider.SourceOrbStack {
		return provider.SourceOrbStack
	}
	src, _, ok := strings.Cut(id, ":")
	if !ok {
		return ""
	}
	switch src {
	case provider.SourceApps, provider.SourceBrew, provider.SourceLaunchd, provider.SourceOrbStack:
		return src
	}
	return ""
}

// collectActionableFor id açık bir kaynak önekine sahipse yalnızca o kaynağı
// okur (ör. apps:* için brew/orbctl beklenmez); değilse tümünü toplar.
func collectActionableFor(dryRun bool, id string) ([]provider.Provider, *action.Executor, []provider.Group) {
	want := sourcePrefix(id)
	var ps []provider.Provider
	for _, p := range provider.Default(runner.Exec{}) {
		if p.Name() == provider.SourceBTM {
			continue
		}
		if want != "" && p.Name() != want {
			continue
		}
		ps = append(ps, p)
	}
	exec := newExecutor(dryRun, ps)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	groups := provider.Collect(ctx, ps)
	exec.Self.Mark(groups)
	return ps, exec, groups
}

// collectActionable aç/kapa yapılabilecek provider'ları (Giriş Öğeleri hariç:
// salt okunur ve yavaş) toplar, öz-koruma kilitlerini işler.
func collectActionable(dryRun bool) ([]provider.Provider, *action.Executor, []provider.Group) {
	return collectActionableFor(dryRun, "")
}

func cmdConfig(args []string, dryRun bool, w io.Writer) error {
	if len(args) != 1 || args[0] != "init" {
		if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
			return errHelp
		}
		return usagef("kullanım: salter config init")
	}
	p := config.Path()
	if dryRun {
		if _, err := os.Stat(p); err == nil {
			return fmt.Errorf("%s zaten var; üstüne yazılmadı", p)
		}
		fmt.Fprintf(w, "[dry-run] örnek config yazılacaktı: %s\n", p)
		return nil
	}
	if err := config.WriteExample(p); err != nil {
		return err
	}
	fmt.Fprintf(w, "örnek config yazıldı: %s\n", p)
	return nil
}

func cmdProfile(args []string, dryRun bool, in io.Reader, w io.Writer) error {
	if len(args) == 0 {
		return usagef("kullanım: salter profile list | salter profile apply <ad> [--yes] [--dry-run]")
	}
	if args[0] == "-h" || args[0] == "--help" {
		return errHelp
	}
	cfg, err := config.Load(config.Path())
	if err != nil {
		return err
	}
	switch args[0] {
	case "list":
		ps := cfg.ProfileList()
		if len(ps) == 0 {
			fmt.Fprintf(w, "profil yok. Örnek için: salter config init (%s)\n", config.Path())
			return nil
		}
		for _, p := range ps {
			fmt.Fprintf(w, "%s  %s\n", p.Name, p.Description)
			if len(p.Stop) > 0 {
				fmt.Fprintf(w, "  durdur: %s\n", strings.Join(p.Stop, ", "))
			}
			if len(p.Start) > 0 {
				fmt.Fprintf(w, "  başlat: %s\n", strings.Join(p.Start, ", "))
			}
		}
		return nil
	case "apply":
	default:
		return usagef("bilinmeyen profil komutu %q (list, apply)", args[0])
	}

	fs := newFlags("profile apply")
	yes := fs.Bool("yes", false, "onay sorma")
	pos, err := parseInterspersed(fs, args[1:])
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usagef("kullanım: salter profile apply <ad> [--yes] [--dry-run]")
	}
	p, ok := cfg.Profiles[pos[0]]
	if !ok {
		var names []string
		for _, x := range cfg.ProfileList() {
			names = append(names, x.Name)
		}
		if len(names) == 0 {
			return fmt.Errorf("profil %q yok; hiç profil tanımlı değil (örnek için: salter config init)", pos[0])
		}
		return fmt.Errorf("profil %q yok (var olanlar: %s)", pos[0], strings.Join(names, ", "))
	}

	ps, exec, groups := collectActionable(dryRun)
	steps := profile.Preview(groups, p, exec)
	printSteps(w, strings.TrimSpace("Profil: "+p.Name+"  "+p.Description), steps)
	n := profile.Counts(steps)[profile.Change]
	if n == 0 {
		fmt.Fprintln(w, "yapılacak bir şey yok")
		return nil
	}
	if !dryRun && cfg.Confirm && !*yes && !ask(in, w, fmt.Sprintf("%d değişiklik uygulansın mı? [e/H] ", n)) {
		fmt.Fprintln(w, "vazgeçildi")
		return nil
	}

	rec, err := profile.LoadRecorder(state.Path(), dryRun)
	if err != nil {
		return fmt.Errorf("state.json okunamadı, profil uygulanmadı: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	results, err := profile.Apply(ctx, exec, p.Name, steps, rec)
	failed := 0
	for _, r := range results {
		if r.Err != nil {
			failed++
			fmt.Fprintf(w, "  ✗ %s: %v\n", r.Step.Item.ID, r.Err)
		} else {
			fmt.Fprintf(w, "  ✓ %s\n", r.Out.Summary())
		}
	}
	if err != nil {
		return err
	}
	if rec != nil && len(results) > failed {
		fmt.Fprintf(w, "önceki durumlar kaydedildi: %s\n", rec.Path)
	}
	if !dryRun {
		reportPorts(ctx, w, ps, results)
	}
	if failed > 0 {
		return fmt.Errorf("%d adım başarısız", failed)
	}
	return nil
}

func cmdRestore(args []string, dryRun bool, in io.Reader, w io.Writer) error {
	fs := newFlags("restore")
	yes := fs.Bool("yes", false, "onay sorma")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 0 {
		return usagef("kullanım: salter restore [--yes] [--dry-run]")
	}
	cfg, err := config.Load(config.Path())
	if err != nil {
		return err
	}
	path := state.Path()
	st, err := state.Load(path)
	if err != nil {
		return err
	}
	if len(st.Changes) == 0 {
		fmt.Fprintln(w, "geri alınacak bir şey yok (state boş)")
		return nil
	}
	ps, exec, groups := collectActionable(dryRun)
	steps := profile.RestorePreview(groups, st, exec)
	printSteps(w, fmt.Sprintf("Restore: %d kayıt (%s)", len(st.Changes), path), steps)
	c := profile.Counts(steps)
	if c[profile.Change] > 0 && !dryRun && cfg.Confirm && !*yes &&
		!ask(in, w, fmt.Sprintf("%d öğe eski haline döndürülsün mü? [e/H] ", c[profile.Change])) {
		fmt.Fprintln(w, "vazgeçildi")
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	results, archive, err := profile.ApplyRestore(ctx, exec, steps, st, path)
	failed := 0
	for _, r := range results {
		if r.Err != nil {
			failed++
			fmt.Fprintf(w, "  ✗ %s: %v\n", r.Step.Item.ID, r.Err)
		} else {
			fmt.Fprintf(w, "  ✓ %s\n", r.Out.Summary())
		}
	}
	if err != nil {
		return err
	}
	if archive != "" {
		fmt.Fprintf(w, "eski state arşivlendi: %s\n", archive)
	}
	if !dryRun {
		reportPorts(ctx, w, ps, results)
	}
	switch {
	case dryRun:
	case len(st.Changes) == 0:
		fmt.Fprintln(w, "her şey eski halinde; state.json silindi")
	default:
		fmt.Fprintf(w, "%d kayıt state'te kaldı (bulunamadı / yapılamaz / başarısız); tekrar restore ile denenebilir\n", len(st.Changes))
	}
	if failed > 0 {
		return fmt.Errorf("%d adım başarısız", failed)
	}
	return nil
}

// reportPorts başarıyla başlatılan öğeleri yeniden okur ve ağ uyarılarını yazar.
func reportPorts(ctx context.Context, w io.Writer, ps []provider.Provider, results []profile.Result) {
	var started []provider.Item
	for _, r := range results {
		if r.Err == nil && r.Step.Action == provider.Start {
			started = append(started, r.Step.Item)
		}
	}
	if len(started) == 0 {
		return
	}
	time.Sleep(time.Second)
	printPortWarnings(ctx, w, provider.Collect(ctx, ps), started)
}

// printPortWarnings başlatılan öğelerin dinlediği portlara bakar (lsof, salt
// okunur): tüm arayüzlerde mi açık, aynı portu başka süreç de dinliyor mu.
func printPortWarnings(ctx context.Context, w io.Writer, groups []provider.Group, items []provider.Item) {
	all, err := netcheck.Listeners(ctx, runner.Exec{})
	if err != nil {
		fmt.Fprintf(w, "  (port kontrolü yapılamadı: %v)\n", err)
		return
	}
	for _, it := range items {
		now, err := findItem(groups, it.ID)
		if err != nil || now.PID == 0 {
			continue
		}
		for _, warn := range netcheck.For(all, now.PID).Warnings() {
			fmt.Fprintf(w, "  ⚠ %s: %s\n", now.Name, warn)
		}
	}
}

func printSteps(w io.Writer, title string, steps []profile.Step) {
	fmt.Fprintln(w, title)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, s := range steps {
		mark := map[profile.Status]string{profile.Change: "→", profile.Already: "=", profile.NotFound: "?", profile.Blocked: "✗"}[s.Status]
		target := s.Target
		if s.Item.ID != "" && s.Item.ID != s.Target {
			target += " (" + s.Item.ID + ")"
		}
		detail := s.Reason
		if s.Status == profile.Change {
			var cmds []string
			for _, c := range s.Plan.Commands {
				cmds = append(cmds, c.String())
			}
			detail = "$ " + strings.Join(cmds, " && ")
		}
		fmt.Fprintf(tw, "  %s %s\t%s\t%s\t%s\n", mark, s.Action.Verb(), target, s.Status, detail)
	}
	tw.Flush()
	for _, s := range steps {
		if s.Status == profile.Change && s.Plan.Warn != "" {
			fmt.Fprintf(w, "  ⚠ %s: %s\n", s.Item.Name, s.Plan.Warn)
		}
	}
}

// parseInterspersed bayrakların konumsal argümanlardan sonra da gelebilmesini
// sağlar (flag paketi ilk konumsal argümanda durur): "stop brew:x --yes".
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, flagError(err)
		}
		if fs.NArg() == 0 {
			return pos, nil
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

func findItem(groups []provider.Group, id string) (provider.Item, error) {
	var similar []string
	for _, g := range groups {
		for _, it := range g.Items {
			if it.ID == id {
				return it, nil
			}
			if strings.Contains(strings.ToLower(it.ID), strings.ToLower(id)) {
				similar = append(similar, it.ID)
			}
		}
	}
	msg := fmt.Sprintf("%q bulunamadı", id)
	if len(similar) > 0 && len(similar) <= 8 {
		msg += "; bunlardan biri mi: " + strings.Join(similar, ", ")
	}
	return provider.Item{}, errors.New(msg)
}

func ask(in io.Reader, w io.Writer, prompt string) bool {
	fmt.Fprint(w, prompt)
	line, _ := bufio.NewReader(in).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "e", "evet", "y", "yes":
		return true
	}
	return false
}

type snapshot struct {
	Confirm bool             `json:"confirm"`
	System  metrics.System   `json:"system"`
	Groups  []provider.Group `json:"groups"`
}

func cmdList(args []string, w io.Writer) error {
	return runList(args, w, provider.Default(runner.Exec{}))
}

func parseSources(raw string) (map[string]bool, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	valid := map[string]bool{
		provider.SourceOrbStack: true,
		provider.SourceBrew:     true,
		provider.SourceLaunchd:  true,
		provider.SourceApps:     true,
		provider.SourceBTM:      true,
	}
	out := map[string]bool{}
	for _, part := range strings.Split(raw, ",") {
		name := strings.TrimSpace(part)
		if name == "" {
			continue
		}
		if !valid[name] {
			return nil, usagef("bilinmeyen kaynak %q (orbstack, brew, launchd, apps, login-items)", name)
		}
		out[name] = true
	}
	if len(out) == 0 {
		return nil, usagef("--source boş olamaz")
	}
	return out, nil
}

func runList(args []string, w io.Writer, allProviders []provider.Provider) error {
	fs := newFlags("list")
	asJSON := fs.Bool("json", false, "JSON çıktı")
	all := fs.Bool("all", false, "korumalı (com.apple.*) öğeleri de göster")
	btm := fs.Bool("login-items", false, "Giriş Öğeleri'ni de oku (yavaş)")
	source := fs.String("source", "", "yalnızca seçili kaynaklar (virgüllü)")
	sample := fs.Duration("sample", 700*time.Millisecond, "CPU örnekleme süresi")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 0 {
		return usagef("salter list argüman almaz (%s); filtrelemek için TUI'de / kullan", strings.Join(pos, " "))
	}
	if *sample < 0 {
		return usagef("--sample negatif olamaz (%s)", *sample)
	}
	wanted, err := parseSources(*source)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	var ps []provider.Provider
	for _, p := range allProviders {
		if wanted != nil {
			if !wanted[p.Name()] {
				continue
			}
		} else if p.Name() == provider.SourceBTM && !*btm {
			continue
		}
		ps = append(ps, p)
	}
	snap := take(ctx, ps, *sample)
	snap.Confirm = config.Default().Confirm
	if cfg, err := config.Load(config.Path()); err == nil {
		snap.Confirm = cfg.Confirm
	}
	action.DetectSelf().Mark(snap.Groups)
	hidden := 0
	if !*all {
		hidden = dropProtected(snap.Groups)
	}
	if *asJSON {
		return writeJSON(w, snap)
	}
	printText(w, snap, hidden)
	return nil
}

// take provider'ları toplar; sample > 0 ise CPU için iki örnek alır.
func take(ctx context.Context, ps []provider.Provider, sample time.Duration) snapshot {
	s := metrics.NewSampler()
	groups := provider.Collect(ctx, ps)
	s.Fill(ctx, groups)
	sys := s.System(ctx)
	if sample > 0 {
		time.Sleep(sample)
		s.Fill(ctx, groups)
		sys = s.System(ctx)
	}
	return snapshot{System: sys, Groups: groups}
}

func dropProtected(groups []provider.Group) (hidden int) {
	for gi := range groups {
		kept := groups[gi].Items[:0]
		for _, it := range groups[gi].Items {
			if it.Protected {
				hidden++
				continue
			}
			kept = append(kept, it)
		}
		groups[gi].Items = kept
	}
	return hidden
}

func printText(w io.Writer, snap snapshot, hidden int) {
	fmt.Fprintf(w, "CPU %.0f%%   RAM %s / %s\n", snap.System.CPU, human(snap.System.MemUsed), human(snap.System.MemTotal))
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, g := range snap.Groups {
		switch {
		case !g.Available:
			fmt.Fprintf(tw, "\n── %s: kullanılamıyor\n", g.Source)
			continue
		case g.Err != "":
			fmt.Fprintf(tw, "\n── %s: HATA: %s\n", g.Source, g.Err)
			if len(g.Items) == 0 {
				continue
			}
		default:
			fmt.Fprintf(tw, "\n── %s (%d)\n", g.Source, len(g.Items))
		}
		for _, it := range g.Items {
			extra := strings.TrimSpace(lockReason(it) + " " + it.Note)
			fmt.Fprintf(tw, "  %s %s\t%s\t%s\t%s\t%s\n",
				symbol(it.State), it.Name, it.State, cpu(it), mem(it), extra)
		}
	}
	tw.Flush()
	if hidden > 0 {
		fmt.Fprintf(w, "\n(%d korumalı com.apple.* öğe gizlendi; --all ile göster)\n", hidden)
	}
}

func symbol(s provider.State) string {
	switch s {
	case provider.Running, provider.Enabled:
		return "●"
	case provider.Loaded:
		return "◐"
	case provider.Failed:
		return "✗"
	}
	return "○"
}

func lockReason(it provider.Item) string {
	switch {
	case it.Protected:
		return "[korumalı]"
	case it.NeedsSudo:
		return "[sudo gerekir]"
	case it.Lock != "":
		return "[kilitli: " + it.Lock + "]"
	}
	return ""
}

func cpu(it provider.Item) string {
	if it.PID == 0 {
		return ""
	}
	return fmt.Sprintf("%.1f%%", it.CPU)
}

func mem(it provider.Item) string {
	if it.MemBytes == 0 {
		return ""
	}
	return human(it.MemBytes)
}

func human(b uint64) string {
	const k = 1024
	switch {
	case b >= k*k*k:
		return fmt.Sprintf("%.1f GB", float64(b)/(k*k*k))
	case b >= k*k:
		return fmt.Sprintf("%.0f MB", float64(b)/(k*k))
	case b >= k:
		return fmt.Sprintf("%.0f KB", float64(b)/k)
	}
	return strings.TrimSpace(fmt.Sprintf("%d B", b))
}
