package provider

import (
	"errors"
	"fmt"
	"regexp"

	"github.com/slymanmrcan/salter/internal/runner"
)

// Action bir öğeye uygulanabilecek değişikliktir.
type Action string

const (
	Start   Action = "start"
	Stop    Action = "stop"
	Disable Action = "disable" // launchd: kalıcı, reboot'tan sağ çıkar
	Enable  Action = "enable"
)

func ParseAction(s string) (Action, error) {
	switch a := Action(s); a {
	case Start, Stop, Disable, Enable:
		return a, nil
	}
	return "", fmt.Errorf("bilinmeyen aksiyon %q (start, stop, disable, enable)", s)
}

// Verb kullanıcıya gösterilen Türkçe fiildir.
func (a Action) Verb() string {
	switch a {
	case Start:
		return "başlat"
	case Stop:
		return "durdur"
	case Disable:
		return "kalıcı kapat (disable)"
	case Enable:
		return "kalıcı aç (enable)"
	}
	return string(a)
}

// Plan bir aksiyonun çalıştıracağı komutlardır. Planlama saf bir işlemdir:
// hiçbir komut çalıştırmaz, yalnızca ne çalıştırılacağını söyler.
type Plan struct {
	Commands []runner.Command
	Warn     string // onay ekranında gösterilecek uyarı
}

// Planner aç/kapa destekleyen provider'ların uyguladığı arayüzdür.
// Komutları ÇALIŞTIRMAZ; çalıştırma yalnızca action.Executor'dan geçer.
type Planner interface {
	Plan(it Item, a Action) (Plan, error)
}

var (
	ErrProtected   = errors.New("korumalı öğe (com.apple.* / sistem): salter dokunmaz")
	ErrNeedsSudo   = errors.New("sudo gerekir: salter sudo çalıştırmaz")
	ErrLocked      = errors.New("kilitli")
	ErrUnsupported = errors.New("bu aksiyon desteklenmiyor")
)

// CheckMutable bir öğenin değiştirilip değiştirilemeyeceğine karar veren
// TEK kontroldür. Executor her aksiyondan önce bunu çağırır.
func CheckMutable(it Item) error {
	switch {
	case it.Protected || isAppleID(it.Label) || isAppleID(it.Name):
		return ErrProtected
	case it.NeedsSudo:
		return ErrNeedsSudo
	case it.Lock != "":
		return fmt.Errorf("%w: %s", ErrLocked, it.Lock)
	}
	return nil
}

// Toggle space tuşunun öğenin şu anki durumuna göre seçtiği aksiyondur.
func Toggle(it Item) (Action, error) {
	switch it.State {
	case Running, Loaded, Failed, Enabled:
		return Stop, nil
	case Stopped, Disabled:
		return Start, nil
	}
	return "", fmt.Errorf("durum bilinmiyor (%s); önce yenile", it.State)
}

// PersistToggle kalıcı aç/kapa (launchd disable/enable) aksiyonunu seçer.
func PersistToggle(it Item) Action {
	if it.Disabled {
		return Enable
	}
	return Disable
}

// Komut argümanına giden adlar için beyaz liste: boşluk, tırnak, ters bölü
// ve baştaki '-' (seçenek sanılmasın) yok.
var (
	reSafeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9@._+-]*$`)
)

func safeName(kind, s string) error {
	if !reSafeName.MatchString(s) {
		return fmt.Errorf("güvensiz %s %q: komut üretilmedi", kind, s)
	}
	return nil
}

func unsupported(a Action, src string) error {
	return fmt.Errorf("%w: %s için %q", ErrUnsupported, src, a)
}
