package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/slymanmrcan/salter/internal/profile"
	"github.com/slymanmrcan/salter/internal/provider"
)

var (
	stTitle   = lipgloss.NewStyle().Bold(true)
	stDim     = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	stRunning = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	stLoaded  = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	stError   = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	stHeader  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("4"))
	stCursor  = lipgloss.NewStyle().Reverse(true)
	stStatus  = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	stDry     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("0")).Background(lipgloss.Color("3"))
	stWarn    = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	stBox     = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("3")).Padding(0, 1)
)

const helpLine = "j/k gezin · space aç/kapa · d kalıcı · p profil · R geri al · / filtre · a korumalı · r yenile · ? yardım · q çık"

const helpText = `salter — tuşlar

  j / k, ↓ / ↑     satırlar arasında gezin
  g / G            başa / sona git
  ctrl+d / ctrl+u  yarım sayfa aşağı / yukarı
  /                filtre (enter: uygula, esc: temizle)
  esc              filtreyi / port uyarılarını temizle
  a                korumalı com.apple.* öğeleri göster/gizle
  r                şimdi yenile (Giriş Öğeleri dahil)
  space            aç/kapa (durumuna göre başlat ya da durdur)
                   launchd: yükle (bootstrap) / kaldır (bootout)
                   uygulama: kibarca kapat (quit); açmak elle
  d                launchd: kalıcı kapat/aç (disable/enable)
  p                profil seç → önizle → onayla
                   (config'teki profiles; örnek: salter config init)
  R                restore: salter'ın start/stop'larını önceki haline döndür
                   (önizle → onayla; state önce arşivlenir)
  ?                bu yardım
  q                çık

İşaretler
  ●  çalışıyor / etkin     ◐  yüklü, süreç yok
  ○  durmuş / kapalı       ✗  hata
  🔒 kilitli: salter dokunmaz (korumalı, sudo gerekir ya da salt okunur)

Her aç/kapa önce çalışacak komutu gösterip onay ister
(config: confirm: false ile kapatılır). --dry-run ile hiçbir komut
gerçekten çalışmaz. Claude ve salter'ın çalıştığı terminal kilitlidir.

Giriş Öğeleri (sfltool) yavaş okunur; ayrı ve seyrek yenilenir.

Bir tuşa basınca kapanır.`

// warnLines alt bantta gösterilecek port uyarı satırlarıdır (en çok 3 satır,
// liste için en az 1 satır kalacak şekilde sınırlandırılır).
func (m *Model) warnLines() []string {
	if len(m.portWarns) == 0 {
		return nil
	}
	avail := min(3, max(m.height-6, 0))
	if avail == 0 {
		return nil
	}
	if len(m.portWarns) <= avail {
		return m.portWarns
	}
	lines := append([]string(nil), m.portWarns[:avail]...)
	lines[avail-1] += fmt.Sprintf(" (+%d daha)", len(m.portWarns)-avail)
	return lines
}

// bodyHeight liste alanının yüksekliği: üst 2 satır, alt 3 satır + port uyarıları.
func (m *Model) bodyHeight() int {
	return max(m.height-5-len(m.warnLines()), 1)
}

func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.WindowTitle = "salter"
	return v
}

func (m Model) render() string {
	if m.showHelp {
		return helpText
	}
	if m.picking {
		return m.renderPicker()
	}
	if m.profView != nil && !m.busy {
		return m.renderProfileView()
	}
	if m.pending != nil && !m.busy {
		return m.renderConfirm()
	}
	var b strings.Builder
	b.WriteString(m.renderTop())
	b.WriteString("\n\n")

	rows := m.rows()
	sel := m.selectable()
	cursorRow := -1
	if m.cursor >= 0 && m.cursor < len(sel) {
		cursorRow = sel[m.cursor]
	}
	h := m.bodyHeight()
	off := scrollOffset(m.offset, cursorRow, h, len(rows))
	nameW := nameWidth(rows, m.width)

	lines := 0
	for i := off; i < len(rows) && lines < h; i++ {
		b.WriteString(m.renderRow(rows[i], nameW, i == cursorRow))
		b.WriteByte('\n')
		lines++
	}
	if len(rows) == 0 && !m.loading {
		b.WriteString(stDim.Render("  (gösterilecek öğe yok)") + "\n")
		lines++
	}
	for ; lines < h; lines++ {
		b.WriteByte('\n')
	}
	b.WriteString(m.renderBottom())
	return b.String()
}

// scrollOffset imleç satırını görünür tutacak ilk satırı hesaplar (minimum kaydırma).
func scrollOffset(off, cursor, height, n int) int {
	if cursor < 0 {
		return 0
	}
	if cursor < off {
		off = cursor
	}
	if cursor >= off+height {
		off = cursor - height + 1
	}
	// İmleç üstündeki grup başlığı görünsün diye bir satır pay bırak.
	if off > 0 && cursor == off {
		off--
	}
	return max(min(off, max(n-height, 0)), 0)
}

func (m Model) renderTop() string {
	s := m.system
	left := stTitle.Render("salter")
	if m.opt.Exec != nil && m.opt.Exec.DryRun {
		left += " " + stDry.Render(" DRY-RUN ")
	}
	left += fmt.Sprintf("   CPU %3.0f%%   RAM %s / %s", s.CPU, human(s.MemUsed), human(s.MemTotal))
	var right []string
	if m.loading {
		right = append(right, "yenileniyor…")
	} else if !m.updated.IsZero() {
		right = append(right, "⟳ "+m.updated.Format("15:04:05"))
	}
	if m.slowBusy {
		right = append(right, "giriş öğeleri okunuyor…")
	}
	r := stDim.Render(strings.Join(right, "  "))
	gap := max(m.width-lipgloss.Width(left)-lipgloss.Width(r), 2)
	return left + strings.Repeat(" ", gap) + r
}

func (m Model) renderRow(r row, nameW int, cursor bool) string {
	g := r.group
	if r.item == nil {
		title := fmt.Sprintf("── %s", g.Source)
		switch {
		case !g.Available && g.Err == "" && g.Source == provider.SourceBTM && m.slowBusy:
			title += stDim.Render("  okunuyor…")
		case !g.Available && g.Err == "":
			title += stDim.Render("  kullanılamıyor")
		case g.Err != "":
			title += " " + stError.Render("HATA: "+g.Err)
		default:
			title += stDim.Render(fmt.Sprintf(" (%d)", r.shown))
		}
		if r.hidden > 0 {
			title += stDim.Render(fmt.Sprintf("  +%d korumalı gizli", r.hidden))
		}
		return ansi.Truncate(stHeader.Render(title), m.width, "…")
	}

	it := r.item
	lock := "  "
	if it.Locked() {
		lock = "🔒"
	}
	cpu, mem := "", ""
	if it.PID > 0 {
		cpu = fmt.Sprintf("%5.1f%%", it.CPU)
	}
	if it.MemBytes > 0 {
		mem = human(it.MemBytes)
	}
	name := ansi.Truncate(it.Name, nameW, "…")
	line := fmt.Sprintf(" %s %s %s %-8s %6s %8s  %s",
		symbol(it.State), lock, pad(name, nameW), it.State, cpu, mem, it.Note)
	line = ansi.Truncate(line, m.width, "…")

	if cursor {
		return stCursor.Render(pad(line, m.width))
	}
	if it.Locked() {
		return stDim.Render(line)
	}
	switch it.State {
	case provider.Running, provider.Enabled:
		return stRunning.Render(line)
	case provider.Loaded:
		return stLoaded.Render(line)
	case provider.Failed:
		return stError.Render(line)
	}
	return line
}

func (m Model) renderBottom() string {
	var detail string
	if it := m.selected(); it != nil {
		parts := []string{it.ID}
		switch {
		case it.Protected:
			parts = append(parts, "korumalı")
		case it.NeedsSudo:
			parts = append(parts, "sudo gerekir")
		case it.Lock != "":
			parts = append(parts, "kilitli: "+it.Lock)
		}
		if it.Path != "" {
			parts = append(parts, it.Path)
		}
		detail = stDim.Render(ansi.Truncate(strings.Join(parts, "  ·  "), m.width, "…"))
	}
	wl := m.warnLines()
	status := ""
	if m.status != "" {
		st := stStatus
		if m.statusErr {
			st = stError
		}
		status = st.Render(ansi.Truncate(m.status, m.width, "…"))
	} else if len(m.portWarns) > 0 && len(wl) == 0 {
		status = stError.Render(ansi.Truncate(m.portWarns[0], m.width, "…"))
	}
	var last string
	switch {
	case m.filtering:
		last = m.filter.View()
	case m.filter.Value() != "":
		last = stDim.Render(ansi.Truncate("filtre: "+m.filter.Value()+"  (esc temizler) · "+helpLine, m.width, "…"))
	case len(m.portWarns) > 0:
		last = stDim.Render(ansi.Truncate("esc uyarıları temizle · "+helpLine, m.width, "…"))
	default:
		last = stDim.Render(ansi.Truncate(helpLine, m.width, "…"))
	}
	parts := []string{detail}
	for _, w := range wl {
		parts = append(parts, stError.Render(ansi.Truncate(w, m.width, "…")))
	}
	parts = append(parts, status, last)
	return strings.Join(parts, "\n")
}

func nameWidth(rows []row, width int) int {
	w := 10
	for _, r := range rows {
		if r.item != nil {
			w = max(w, lipgloss.Width(r.item.Name))
		}
	}
	// sembol+kilit+durum+cpu+ram ≈ 36 sütun; nota en az 12 kalsın
	return max(min(w, width-48), 10)
}

func pad(s string, w int) string {
	if d := w - lipgloss.Width(s); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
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
	return fmt.Sprintf("%d B", b)
}

// renderConfirm çalışacak komutları ve uyarıyı gösteren onay ekranıdır.
func (m Model) renderConfirm() string {
	p := m.pending
	w := max(min(m.width-4, 90), 20)
	var b strings.Builder
	title := "Onay"
	if m.opt.Exec.DryRun {
		title += "  " + stDry.Render(" DRY-RUN: hiçbir şey çalışmayacak ")
	}
	b.WriteString(stTitle.Render(title) + "\n\n")
	fmt.Fprintf(&b, "%s  (%s)\n→ %s\n\n", p.item.ID, p.item.State, stTitle.Render(p.act.Verb()))
	b.WriteString("Çalışacak komut:\n")
	for _, c := range p.plan.Commands {
		b.WriteString("  $ " + c.String() + "\n")
	}
	if p.plan.Warn != "" {
		b.WriteString("\n" + stWarn.Render(ansi.Wrap("⚠ "+p.plan.Warn, w-4, " ")) + "\n")
	}
	b.WriteString("\n" + stDim.Render("y/enter: onayla   n/esc: vazgeç"))
	box := stBox.Width(w).Render(b.String())
	return m.renderTop() + "\n\n" + box
}

func (m Model) renderPicker() string {
	var b strings.Builder
	b.WriteString(stTitle.Render("Profil seç") + "\n\n")
	for i, p := range m.opt.Profiles {
		line := fmt.Sprintf(" %s  %s", p.Name, stDim.Render(p.Description))
		if i == m.pickCursor {
			line = stCursor.Render(fmt.Sprintf(" %s  %s", p.Name, p.Description))
		}
		b.WriteString(line + "\n")
	}
	b.WriteString("\n" + stDim.Render("j/k seç · enter önizle · esc kapat"))
	return m.renderTop() + "\n\n" + stBox.Width(max(min(m.width-4, 90), 20)).Render(b.String())
}

func (m Model) renderProfileView() string {
	pv := m.profView
	w := max(min(m.width-4, 100), 20)
	var b strings.Builder
	title := "Profil: " + pv.p.Name
	if pv.restore {
		title = "Restore: salter dokunmadan önceki haline döndür"
	}
	if m.opt.Exec.DryRun {
		title += "  " + stDry.Render(" DRY-RUN: hiçbir şey çalışmayacak ")
	}
	b.WriteString(stTitle.Render(title))
	if pv.p.Description != "" {
		b.WriteString("  " + stDim.Render(pv.p.Description))
	}
	b.WriteString("\n\n")
	for _, s := range pv.steps {
		target := s.Target
		if s.Item.ID != "" && s.Item.ID != s.Target {
			target += " (" + s.Item.ID + ")"
		}
		detail := s.Reason
		st := stDim
		mark := "="
		switch s.Status {
		case profile.Change:
			mark, st = "→", stTitle
			var cmds []string
			for _, c := range s.Plan.Commands {
				cmds = append(cmds, c.String())
			}
			detail = "$ " + strings.Join(cmds, " && ")
		case profile.NotFound:
			mark = "?"
		case profile.Blocked:
			mark, st = "✗", stError
		}
		line := fmt.Sprintf("%s %-7s %s — %s", mark, s.Action.Verb(), target, s.Status)
		b.WriteString(st.Render(ansi.Truncate(line, w-4, "…")) + "\n")
		if detail != "" {
			b.WriteString(stDim.Render(ansi.Truncate("    "+detail, w-4, "…")) + "\n")
		}
	}
	for _, s := range pv.steps {
		if s.Status == profile.Change && s.Plan.Warn != "" {
			b.WriteString("\n" + stWarn.Render(ansi.Wrap("⚠ "+s.Item.Name+": "+s.Plan.Warn, w-4, " ")))
		}
	}
	c := profile.Counts(pv.steps)
	b.WriteString(fmt.Sprintf("\n\n%d değişecek · %d zaten öyle · %d bulunamadı · %d yapılamaz\n",
		c[profile.Change], c[profile.Already], c[profile.NotFound], c[profile.Blocked]))
	switch {
	case c[profile.Change] > 0:
		b.WriteString(stDim.Render("y/enter: uygula   n/esc: vazgeç"))
	case pv.restore && c[profile.Already] > 0:
		b.WriteString(stDim.Render("hepsi zaten eski halinde · y/enter: kayıtları temizle   n/esc: vazgeç"))
	default:
		b.WriteString(stDim.Render("yapılacak bir şey yok · esc: kapat"))
	}
	return m.renderTop() + "\n\n" + stBox.Width(w).Render(b.String())
}
