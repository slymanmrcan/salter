// Package tui salter'ın Bubble Tea arayüzüdür.
package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/slymanmrcan/salter/internal/action"
	"github.com/slymanmrcan/salter/internal/config"
	"github.com/slymanmrcan/salter/internal/metrics"
	"github.com/slymanmrcan/salter/internal/profile"
	"github.com/slymanmrcan/salter/internal/provider"
	"github.com/slymanmrcan/salter/internal/state"
)

const (
	collectTimeout = 30 * time.Second
	actionTimeout  = 90 * time.Second // orbctl start/stop yavaş olabilir
)

// Options TUI'nin bağımlılıklarıdır; testlerde sahte provider'lar verilir.
type Options struct {
	Fast          []provider.Provider // her RefreshInterval'da
	Slow          provider.Provider   // Giriş Öğeleri; nil olabilir
	Sampler       *metrics.Sampler
	Refresh       time.Duration
	SlowRefresh   time.Duration
	SystemMetrics func(context.Context) metrics.System
	// Exec nil ise aç/kapa kapalıdır (salt okunur).
	Exec *action.Executor
	// Confirm her aç/kapa öncesi onay ekranı gösterir.
	Confirm bool
	// Profiles p tuşuyla seçilen profiller (ada göre sıralı).
	Profiles []config.Profile
	// StatePath değişikliklerin (profil ve tekil start/stop) kaydedildiği state.json.
	StatePath string
	// Ports başlatılan sürecin dinlediği portlar için uyarı üretir (nil: kontrol yok).
	Ports func(ctx context.Context, pid int) ([]string, error)
}

// portDelay başlatmadan sonra portların açılması için verilen süredir.
var portDelay = time.Second

// profileView seçilen profilin ya da restore'un önizlemesidir.
type profileView struct {
	p       config.Profile
	steps   []profile.Step
	restore bool         // R: state.json'daki kayıtları geri al
	st      *state.State // restore için
}

// pendingAction onay bekleyen ya da çalışan aksiyondur.
type pendingAction struct {
	item provider.Item
	act  provider.Action
	plan provider.Plan
}

type Model struct {
	opt Options

	fast     []provider.Group
	slow     *provider.Group
	system   metrics.System
	updated  time.Time
	loading  bool
	slowBusy bool
	gen      int // eski tick zincirlerini yok saymak için

	cursor        int
	offset        int
	selectedID    string
	filter        textinput.Model
	filtering     bool
	showProtected bool
	showHelp      bool
	status        string
	statusErr     bool
	portWarns     []string // başlatma sonrası ağ uyarıları (yön tuşlarıyla silinmez, esc ile temizlenir)
	pending       *pendingAction
	busy          bool // aksiyon çalışıyor
	picking       bool // profil seçici açık
	pickCursor    int
	profView      *profileView
	watch         map[string]int // başlatılan öğe id → port kontrolü için kalan deneme
	width, height int
}

func New(opt Options) Model {
	ti := textinput.New()
	ti.Prompt = "/"
	ti.Placeholder = "ad, label veya kaynak"
	return Model{opt: opt, filter: ti, loading: true, slowBusy: opt.Slow != nil, width: 100, height: 30}
}

// --- mesajlar ---

type fastMsg struct {
	groups []provider.Group
	system metrics.System
}
type slowMsg struct{ group provider.Group }
type tickMsg struct{ gen int }
type slowTickMsg struct{}
type profileMsg struct {
	name    string
	results []profile.Result
	err     error
	restore bool
	left    int // restore: state'te kalan kayıt
}
type portMsg struct {
	name  string
	warns []string
	err   error
}
type actionMsg struct {
	out action.Outcome
	err error
}

func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.collectFast()}
	if m.opt.Slow != nil {
		cmds = append(cmds, m.collectSlow())
	}
	return tea.Batch(cmds...)
}

func (m Model) collectFast() tea.Cmd {
	opt := m.opt
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), collectTimeout)
		defer cancel()
		groups := provider.Collect(ctx, opt.Fast)
		if opt.Exec != nil {
			opt.Exec.Self.Mark(groups)
		}
		if opt.Sampler != nil {
			opt.Sampler.Fill(ctx, groups)
		}
		var sys metrics.System
		if opt.SystemMetrics != nil {
			sys = opt.SystemMetrics(ctx)
		}
		return fastMsg{groups: groups, system: sys}
	}
}

func (m Model) collectSlow() tea.Cmd {
	p := m.opt.Slow
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*collectTimeout)
		defer cancel()
		return slowMsg{group: provider.Collect(ctx, []provider.Provider{p})[0]}
	}
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.clamp()
		return m, nil

	case fastMsg:
		m.fast, m.system, m.updated, m.loading = msg.groups, msg.system, time.Now(), false
		m.annotate()
		m.restoreSelection()
		m.gen++
		next := m.opt.Refresh
		if m.gen == 1 {
			next = time.Second // CPU yüzdesi için ikinci örneği erken al
		}
		gen := m.gen
		cmds := append(m.portChecks(), tea.Tick(next, func(time.Time) tea.Msg { return tickMsg{gen} }))
		return m, tea.Batch(cmds...)

	case portMsg:
		switch {
		case msg.err != nil:
			m.status, m.statusErr = fmt.Sprintf("%s: port kontrolü yapılamadı (%v)", msg.name, msg.err), false
		case len(msg.warns) > 0:
			w := "⚠ " + msg.name + ": " + strings.Join(msg.warns, " · ")
			if !slices.Contains(m.portWarns, w) {
				m.portWarns = append(m.portWarns, w)
			}
			m.clamp()
		}
		return m, nil

	case slowMsg:
		g := msg.group
		m.slow, m.slowBusy = &g, false
		m.annotate()
		m.restoreSelection()
		return m, tea.Tick(m.opt.SlowRefresh, func(time.Time) tea.Msg { return slowTickMsg{} })

	case tickMsg:
		if msg.gen != m.gen || m.loading {
			return m, nil
		}
		m.loading = true
		return m, m.collectFast()

	case slowTickMsg:
		if m.slowBusy || m.opt.Slow == nil {
			return m, nil
		}
		m.slowBusy = true
		return m, m.collectSlow()

	case actionMsg:
		m.busy, m.pending = false, nil
		if msg.err != nil {
			m.setError(msg.err)
		} else {
			m.status, m.statusErr = msg.out.Summary(), false
			if msg.out.Action == provider.Start && !msg.out.DryRun {
				m.watchPorts(msg.out.Item.ID)
			}
		}
		if m.loading {
			return m, nil
		}
		m.loading = true
		return m, m.collectFast()

	case profileMsg:
		m.busy, m.profView = false, nil
		ok, failed := 0, 0
		for _, r := range msg.results {
			if r.Err != nil {
				failed++
			} else {
				ok++
			}
		}
		m.status, m.statusErr = fmt.Sprintf("profil %s: %d ✓", msg.name, ok), false
		if msg.restore {
			m.status = fmt.Sprintf("restore: %d ✓", ok)
			if msg.left > 0 {
				m.status += fmt.Sprintf(", %d kayıt state'te kaldı", msg.left)
			}
		}
		if failed > 0 {
			m.status += fmt.Sprintf(", %d ✗ (%s)", failed, firstErr(msg.results))
			m.statusErr = true
		}
		if m.opt.Exec != nil && !m.opt.Exec.DryRun {
			for _, r := range msg.results {
				if r.Err == nil && r.Step.Action == provider.Start {
					m.watchPorts(r.Step.Item.ID)
				}
			}
		}
		if m.opt.Exec != nil && m.opt.Exec.DryRun {
			m.status = "[dry-run] " + m.status + " — hiçbir şey çalışmadı"
		}
		if msg.err != nil {
			m.setError(msg.err)
		}
		if m.loading {
			return m, nil
		}
		m.loading = true
		return m, m.collectFast()

	case tea.KeyPressMsg:
		if m.profView != nil {
			return m.updateProfileView(msg)
		}
		if m.picking {
			return m.updatePicker(msg)
		}
		if m.pending != nil {
			return m.updateConfirm(msg)
		}
		if m.filtering {
			return m.updateFilter(msg)
		}
		return m.updateKeys(msg)
	}
	return m, nil
}

func (m Model) updateFilter(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.filtering = false
		m.filter.Blur()
		m.filter.SetValue("")
		m.cursor, m.offset = 0, 0
		return m, nil
	case "enter":
		m.filtering = false
		m.filter.Blur()
		return m, nil
	case "ctrl+c":
		return m, tea.Quit
	}
	var cmd tea.Cmd
	m.filter, cmd = m.filter.Update(msg)
	m.cursor, m.offset = 0, 0
	m.clamp()
	m.rememberSelection()
	return m, cmd
}

func (m Model) updateKeys(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.showHelp {
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		}
		m.showHelp = false
		return m, nil
	}
	m.status, m.statusErr = "", false
	switch msg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "j", "down":
		m.cursor++
	case "k", "up":
		m.cursor--
	case "g", "home":
		m.cursor = 0
	case "G", "end":
		m.cursor = len(m.selectable()) - 1
	case "pgdown", "ctrl+d":
		m.cursor += m.bodyHeight() / 2
	case "pgup", "ctrl+u":
		m.cursor -= m.bodyHeight() / 2
	case "/":
		m.filtering = true
		return m, m.filter.Focus()
	case "esc":
		if m.filter.Value() != "" {
			m.filter.SetValue("")
			m.cursor = 0
		} else if len(m.portWarns) > 0 {
			m.portWarns = nil
		}
	case "a":
		m.showProtected = !m.showProtected
		m.restoreSelection()
		return m, nil
	case "?":
		m.showHelp = true
	case "r":
		var cmds []tea.Cmd
		if !m.loading {
			m.loading = true
			cmds = append(cmds, m.collectFast())
		}
		if m.opt.Slow != nil && !m.slowBusy {
			m.slowBusy = true
			cmds = append(cmds, m.collectSlow())
		}
		return m, tea.Batch(cmds...)
	case "space":
		if it := m.selected(); it != nil {
			a, err := provider.Toggle(*it)
			if err != nil {
				m.setError(err)
				return m, nil
			}
			return m.begin(*it, a)
		}
	case "d":
		if it := m.selected(); it != nil {
			if it.Source != provider.SourceLaunchd {
				m.setError(fmt.Errorf("kalıcı aç/kapa (d) yalnızca launchd ajanları için"))
				return m, nil
			}
			return m.begin(*it, provider.PersistToggle(*it))
		}
	case "R":
		return m.beginRestore()
	case "p":
		switch {
		case m.opt.Exec == nil:
			m.setError(fmt.Errorf("aç/kapa bu oturumda kapalı"))
		case len(m.opt.Profiles) == 0:
			m.setError(fmt.Errorf("profil yok: salter config init ile örnek oluştur (%s)", config.Path()))
		case m.busy:
			m.status = "önceki işlem sürüyor…"
		default:
			m.picking, m.pickCursor = true, 0
		}
		return m, nil
	}
	m.clamp()
	m.rememberSelection()
	return m, nil
}

// beginRestore state.json'ı okur ve restore önizlemesini açar; hiçbir şey çalıştırmaz.
func (m Model) beginRestore() (tea.Model, tea.Cmd) {
	switch {
	case m.opt.Exec == nil:
		m.setError(fmt.Errorf("aç/kapa bu oturumda kapalı"))
		return m, nil
	case m.busy:
		m.status, m.statusErr = "önceki işlem sürüyor…", false
		return m, nil
	case m.opt.StatePath == "":
		m.setError(fmt.Errorf("state yolu yok; restore kapalı"))
		return m, nil
	}
	st, err := state.Load(m.opt.StatePath)
	if err != nil {
		m.setError(err)
		return m, nil
	}
	if len(st.Changes) == 0 {
		m.status, m.statusErr = "geri alınacak bir şey yok (state boş)", false
		return m, nil
	}
	m.profView = &profileView{
		p:       config.Profile{Name: "restore", Description: fmt.Sprintf("%d kayıt · %s", len(st.Changes), m.opt.StatePath)},
		steps:   profile.RestorePreview(m.fast, st, m.opt.Exec),
		restore: true,
		st:      st,
	}
	return m, nil
}

// watchPorts başlatılan öğeyi sonraki yenilemelerde port kontrolüne alır.
func (m *Model) watchPorts(id string) {
	if m.opt.Ports == nil {
		return
	}
	if m.watch == nil {
		m.watch = map[string]int{}
	}
	m.watch[id] = 3 // pid birkaç yenileme içinde görünmezse vazgeç
}

// portChecks izlenen öğelerden pid'i görünenler için kontrol komutları üretir.
func (m *Model) portChecks() []tea.Cmd {
	if len(m.watch) == 0 {
		return nil
	}
	var cmds []tea.Cmd
	for id, tries := range m.watch {
		it := m.find(id)
		switch {
		case it != nil && it.PID > 0:
			delete(m.watch, id)
			name, pid, check := it.Name, it.PID, m.opt.Ports
			cmds = append(cmds, func() tea.Msg {
				time.Sleep(portDelay)
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				w, err := check(ctx, pid)
				return portMsg{name: name, warns: w, err: err}
			})
		case tries <= 1:
			delete(m.watch, id)
		default:
			m.watch[id] = tries - 1
		}
	}
	return cmds
}

func (m *Model) find(id string) *provider.Item {
	for gi := range m.fast {
		for ii := range m.fast[gi].Items {
			if m.fast[gi].Items[ii].ID == id {
				return &m.fast[gi].Items[ii]
			}
		}
	}
	return nil
}

func (m *Model) setError(err error) {
	m.status, m.statusErr = "✗ "+err.Error(), true
}

// begin aksiyonu planlar; kilitli öğede plan üretilmez ve hiçbir şey çalışmaz.
// Onay açıksa onay ekranını gösterir, değilse doğrudan çalıştırır.
func (m Model) begin(it provider.Item, a provider.Action) (tea.Model, tea.Cmd) {
	if m.opt.Exec == nil {
		m.setError(fmt.Errorf("aç/kapa bu oturumda kapalı"))
		return m, nil
	}
	if m.busy {
		m.status, m.statusErr = "önceki işlem sürüyor…", false
		return m, nil
	}
	plan, err := m.opt.Exec.Plan(it, a)
	if err != nil {
		m.setError(fmt.Errorf("%s: %w", it.Name, err))
		return m, nil
	}
	m.pending = &pendingAction{item: it, act: a, plan: plan}
	if !m.opt.Confirm {
		return m.execute()
	}
	return m, nil
}

func (m Model) execute() (tea.Model, tea.Cmd) {
	p, exec, path := *m.pending, m.opt.Exec, m.opt.StatePath
	m.busy = true
	m.portWarns = nil
	m.status, m.statusErr = fmt.Sprintf("%s: %s…", p.item.Name, p.act.Verb()), false
	return m, func() tea.Msg {
		// State işlemden önce okunur: bozuksa hiçbir şey çalışmaz.
		var rec *profile.Recorder
		if profile.Tracked(p.act) {
			var err error
			if rec, err = profile.LoadRecorder(path, exec.DryRun); err != nil {
				return actionMsg{err: fmt.Errorf("state.json okunamadı, işlem yapılmadı: %w", err)}
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), actionTimeout)
		defer cancel()
		out, err := exec.Do(ctx, p.item, p.act)
		if err == nil && !exec.DryRun {
			if err := rec.Note(p.item, p.act, ""); err != nil {
				return actionMsg{out: out, err: fmt.Errorf("%s yapıldı ama state.json'a yazılamadı, restore bunu geri alamaz: %w", p.item.Name, err)}
			}
		}
		return actionMsg{out: out, err: err}
	}
}

func (m Model) updateConfirm(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.busy {
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		return m, nil
	}
	switch msg.String() {
	case "y", "e", "enter":
		return m.execute()
	case "n", "h", "esc", "q":
		m.pending = nil
		m.status, m.statusErr = "vazgeçildi", false
	case "ctrl+c":
		return m, tea.Quit
	}
	return m, nil
}

func (m Model) updatePicker(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "j", "down":
		m.pickCursor = min(m.pickCursor+1, len(m.opt.Profiles)-1)
	case "k", "up":
		m.pickCursor = max(m.pickCursor-1, 0)
	case "enter", "space":
		p := m.opt.Profiles[m.pickCursor]
		m.picking = false
		m.profView = &profileView{p: p, steps: profile.Preview(m.fast, p, m.opt.Exec)}
	case "esc", "q", "p":
		m.picking = false
	case "ctrl+c":
		return m, tea.Quit
	}
	return m, nil
}

func (m Model) updateProfileView(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.busy {
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		return m, nil
	}
	switch msg.String() {
	case "y", "e", "enter":
		c := profile.Counts(m.profView.steps)
		// restore'da "zaten eski halinde" kayıtlar da uygulanınca state'ten temizlenir.
		if c[profile.Change] == 0 && !(m.profView.restore && c[profile.Already] > 0) {
			m.profView = nil
			m.status, m.statusErr = "yapılacak bir şey yok", false
			return m, nil
		}
		return m.applyProfile()
	case "n", "h", "esc", "q":
		m.profView = nil
		m.status, m.statusErr = "vazgeçildi", false
	case "ctrl+c":
		return m, tea.Quit
	}
	return m, nil
}

func (m Model) applyProfile() (tea.Model, tea.Cmd) {
	pv, exec, path := *m.profView, m.opt.Exec, m.opt.StatePath
	m.busy = true
	m.portWarns = nil
	if pv.restore {
		m.status, m.statusErr = "restore uygulanıyor…", false
		return m, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			res, _, err := profile.ApplyRestore(ctx, exec, pv.steps, pv.st, path)
			if errors.Is(err, profile.ErrStateChanged) {
				err = fmt.Errorf("state.json önizlemeden sonra değişti; R ile yeniden önizle")
			}
			return profileMsg{name: "restore", results: res, err: err, restore: true, left: len(pv.st.Changes)}
		}
	}
	m.status, m.statusErr = "profil "+pv.p.Name+" uygulanıyor…", false
	return m, func() tea.Msg {
		var rec *profile.Recorder
		if !exec.DryRun && path != "" {
			st, err := state.Load(path)
			if err != nil {
				return profileMsg{name: pv.p.Name, err: fmt.Errorf("state.json okunamadı, profil uygulanmadı: %w", err)}
			}
			rec = &profile.Recorder{State: st, Path: path}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		res, err := profile.Apply(ctx, exec, pv.p.Name, pv.steps, rec)
		return profileMsg{name: pv.p.Name, results: res, err: err}
	}
}

func firstErr(rs []profile.Result) string {
	for _, r := range rs {
		if r.Err != nil {
			return r.Step.Item.Name + ": " + r.Err.Error()
		}
	}
	return ""
}

// annotate Giriş Öğeleri'nden gelen notları (ör. "arka plan izni kapalı")
// hızlı gruplara işler.
func (m *Model) annotate() {
	if m.slow != nil && m.opt.Slow != nil {
		provider.ApplyAnnotations([]provider.Provider{m.opt.Slow}, m.fast)
	}
}

// --- satırlar ---

type row struct {
	group  *provider.Group
	item   *provider.Item // nil ise grup başlığı
	hidden int            // başlıkta: gizlenen korumalı öğe sayısı
	shown  int            // başlıkta: görünen öğe sayısı
}

func (m *Model) groups() []*provider.Group {
	var out []*provider.Group
	for i := range m.fast {
		out = append(out, &m.fast[i])
	}
	if m.slow != nil {
		out = append(out, m.slow)
	}
	return out
}

func (m *Model) rows() []row {
	q := strings.ToLower(strings.TrimSpace(m.filter.Value()))
	var rows []row
	for _, g := range m.groups() {
		header := row{group: g}
		var items []row
		for i := range g.Items {
			it := &g.Items[i]
			if it.Protected && !m.showProtected {
				header.hidden++
				continue
			}
			if q != "" && !matches(it, q) {
				continue
			}
			items = append(items, row{group: g, item: it})
		}
		if q != "" && len(items) == 0 && g.Err == "" {
			continue
		}
		header.shown = len(items)
		rows = append(rows, header)
		rows = append(rows, items...)
	}
	return rows
}

func matches(it *provider.Item, q string) bool {
	for _, s := range []string{it.Name, it.Label, it.Source, it.Note} {
		if strings.Contains(strings.ToLower(s), q) {
			return true
		}
	}
	return false
}

// selectable imleçle gezilebilen satırların rows() içindeki indeksleri.
func (m *Model) selectable() []int {
	var idx []int
	for i, r := range m.rows() {
		if r.item != nil {
			idx = append(idx, i)
		}
	}
	return idx
}

func (m *Model) selected() *provider.Item {
	sel := m.selectable()
	if m.cursor < 0 || m.cursor >= len(sel) {
		return nil
	}
	return m.rows()[sel[m.cursor]].item
}

func (m *Model) rememberSelection() {
	if it := m.selected(); it != nil {
		m.selectedID = it.ID
	}
}

// restoreSelection yenilemeden sonra imleci aynı öğede tutar.
func (m *Model) restoreSelection() {
	if m.selectedID != "" {
		rows := m.rows()
		for ci, ri := range m.selectable() {
			if rows[ri].item.ID == m.selectedID {
				m.cursor = ci
				m.clamp()
				return
			}
		}
	}
	m.clamp()
	m.rememberSelection()
}

func (m *Model) clamp() {
	n := len(m.selectable())
	if m.cursor >= n {
		m.cursor = n - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	// kaydırmayı imlece göre güncelle
	sel := m.selectable()
	cur := -1
	if m.cursor < len(sel) {
		cur = sel[m.cursor]
	}
	m.offset = scrollOffset(m.offset, cur, m.bodyHeight(), len(m.rows()))
}
