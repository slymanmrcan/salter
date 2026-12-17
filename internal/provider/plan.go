package provider

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/slymanmrcan/salter/internal/runner"
)

// Bu dosyadaki Plan metotları saf planlayıcılardır: komut ÇALIŞTIRMAZLAR.
// Kilit/koruma kontrolü burada değil, action.Executor'da (CheckMutable) yapılır.

var (
	errAlreadyRunning = errors.New("zaten çalışıyor")
	errAlreadyStopped = errors.New("zaten durmuş")
)

// --- brew ---

func (b *Brew) Plan(it Item, a Action) (Plan, error) {
	if err := safeName("brew servis adı", it.Name); err != nil {
		return Plan{}, err
	}
	switch a {
	case Start:
		if it.State == Running {
			return Plan{}, errAlreadyRunning
		}
		return Plan{
			Commands: []runner.Command{runner.Cmd("brew", "services", "start", it.Name)},
			Warn:     "brew servisi girişte otomatik başlayacak şekilde de kaydedilir.",
		}, nil
	case Stop:
		if it.State == Stopped {
			return Plan{}, errAlreadyStopped
		}
		warn := "Girişte otomatik başlatma kaydı da kaldırılır."
		if strings.Contains(it.Path, "/Library/LaunchAgents/") {
			warn += " Plist dosyası (" + it.Path + ") silinir; önceden özel bir plist varsa geri gelmez."
		}
		return Plan{
			Commands: []runner.Command{runner.Cmd("brew", "services", "stop", it.Name)},
			Warn:     warn,
		}, nil
	}
	return Plan{}, unsupported(a, SourceBrew)
}

// --- OrbStack ---

func (o *OrbStack) Plan(it Item, a Action) (Plan, error) {
	switch a {
	case Start:
		if it.State == Running {
			return Plan{}, errAlreadyRunning
		}
		return Plan{Commands: []runner.Command{runner.Cmd("orbctl", "start")}}, nil
	case Stop:
		if it.State == Stopped {
			return Plan{}, errAlreadyStopped
		}
		// -f asla: zorla durdurma veri kaybına yol açabilir.
		return Plan{
			Commands: []runner.Command{runner.Cmd("orbctl", "stop")},
			Warn:     "OrbStack tamamen durur: çalışan TÜM container'lar ve Linux makineleri kapanır. (orbctl start önceki durumu geri getirir.)",
		}, nil
	}
	return Plan{}, unsupported(a, SourceOrbStack)
}

// --- launchd ---

func (l *Launchd) Plan(it Item, a Action) (Plan, error) {
	if err := safeName("launchd label", it.Label); err != nil {
		return Plan{}, err
	}
	domain := fmt.Sprintf("gui/%d", l.UID)
	target := domain + "/" + it.Label
	switch a {
	case Stop:
		if it.State == Stopped {
			return Plan{}, errors.New("zaten yüklü değil")
		}
		return Plan{
			Commands: []runner.Command{runner.Cmd("launchctl", "bootout", target)},
			Warn:     "Ajan launchd'den kaldırılır (unload). Bir sonraki girişte yine yüklenir; kalıcı kapatmak için disable (d).",
		}, nil
	case Start:
		if it.State != Stopped {
			return Plan{}, fmt.Errorf("zaten yüklü (%s)", it.State)
		}
		if it.Disabled {
			return Plan{}, errors.New("kalıcı olarak disabled: önce enable (d)")
		}
		if err := l.ownPlist(it.Path, it.Label); err != nil {
			return Plan{}, err
		}
		return Plan{
			Commands: []runner.Command{runner.Cmd("launchctl", "bootstrap", domain, it.Path)},
			Warn:     "Ajan yüklenir; plist'te RunAtLoad varsa hemen çalışır.",
		}, nil
	case Disable:
		if it.Disabled {
			return Plan{}, errors.New("zaten disabled")
		}
		return Plan{
			Commands: []runner.Command{runner.Cmd("launchctl", "disable", target)},
			Warn:     "launchd'nin kalıcı disabled listesine yazılır, yeniden başlatmadan sağ çıkar. Çalışıyorsa DURMAZ; yalnızca yeniden yüklenmesini engeller.",
		}, nil
	case Enable:
		if !it.Disabled {
			return Plan{}, errors.New("zaten enabled")
		}
		return Plan{
			Commands: []runner.Command{runner.Cmd("launchctl", "enable", target)},
			Warn:     "Kalıcı disabled kaydı kaldırılır; ajan kendiliğinden yüklenmez (start ile yükle).",
		}, nil
	}
	return Plan{}, unsupported(a, SourceLaunchd)
}

// ownPlist yalnızca ~/Library/LaunchAgents içindeki, Label'ı öğeyle aynı olan
// normal .plist dosyalarına izin verir.
func (l *Launchd) ownPlist(path, label string) error {
	if path == "" {
		return errors.New("plist yolu bilinmiyor")
	}
	clean := filepath.Clean(path)
	if !filepath.IsAbs(clean) || filepath.Dir(clean) != filepath.Clean(l.UserDir) || !strings.HasSuffix(clean, ".plist") {
		return fmt.Errorf("plist %s içinde değil: %s", l.UserDir, path)
	}
	fi, err := os.Lstat(clean)
	if err != nil {
		return fmt.Errorf("plist okunamadı: %w", err)
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("plist normal bir dosya değil (symlink?): %s", path)
	}
	a := readAgentPlist(clean)
	if a.Problem != "" {
		return fmt.Errorf("plist yüklenemez: %s", a.Problem)
	}
	if a.Label != label {
		return fmt.Errorf("plist Label'ı (%s) öğeyle (%s) uyuşmuyor", a.Label, label)
	}
	return nil
}

// --- uygulamalar ---

func (*Apps) Plan(it Item, a Action) (Plan, error) {
	switch a {
	case Stop:
		if err := safeName("bundle id", it.Label); err != nil {
			return Plan{}, err
		}
		// Yalnızca o uygulamaya "quit" Apple Event'i; kill yok, System Events yok.
		return Plan{
			Commands: []runner.Command{runner.Cmd("osascript", "-e", `quit app id "`+it.Label+`"`)},
			Warn:     "Uygulamaya kibarca kapanması söylenir (kill yok); kaydedilmemiş belge varsa sorabilir. İlk seferde macOS Otomasyon izni isteyebilir.",
		}, nil
	case Start:
		// Uygulamalar listede yalnızca çalışırken görünür; başlatma restore'da
		// (state.json'daki bundle id ile) kullanılır.
		if it.State == Running {
			return Plan{}, errAlreadyRunning
		}
		if err := safeName("bundle id", it.Label); err != nil {
			return Plan{}, err
		}
		return Plan{Commands: []runner.Command{runner.Cmd("open", "-g", "-b", it.Label)}}, nil
	}
	return Plan{}, unsupported(a, SourceApps)
}
