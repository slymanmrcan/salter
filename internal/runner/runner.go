// Package runner, salter'ın çalıştırdığı tüm dış komutların geçtiği tek kapıdır.
// Gerçekte Exec, testlerde Fake, --dry-run'da DryRun (hiçbir şey çalıştırmaz, sadece kaydeder).
package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// Result bir komutun çıktısıdır. Sıfırdan farklı çıkış kodu hata sayılmaz;
// bazı araçlar (orbctl status) durumu çıkış koduyla bildirir.
type Result struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

// Runner dış komut çalıştırır. Hata yalnızca komut hiç başlatılamadığında
// (bulunamadı, zaman aşımı vb.) döner.
type Runner interface {
	Run(ctx context.Context, name string, args ...string) (Result, error)
	LookPath(name string) (string, error)
}

// DefaultTimeout tek bir komut için üst sınırdır.
const DefaultTimeout = 15 * time.Second

// Exec gerçek komutları os/exec ile çalıştırır.
type Exec struct{}

func (Exec) LookPath(name string) (string, error) { return exec.LookPath(name) }

func (Exec) Run(ctx context.Context, name string, args ...string) (Result, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, DefaultTimeout)
		defer cancel()
	}
	var out, errb bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	res := Result{Stdout: out.Bytes(), Stderr: errb.Bytes()}
	var ee *exec.ExitError
	switch {
	case err == nil:
		return res, nil
	case ctx.Err() != nil:
		return res, &CmdError{Cmd: Cmdline(name, args...), Err: ctx.Err()}
	case errors.As(err, &ee):
		res.ExitCode = ee.ExitCode()
		return res, nil
	default:
		return res, &CmdError{Cmd: Cmdline(name, args...), Err: err}
	}
}

// CmdError bir komutun hiç başlatılamadığı ya da yarıda kesildiği durumdur.
// Mesaj Türkçedir; alttaki hata errors.Is/As için korunur.
type CmdError struct {
	Cmd string
	Err error
}

func (e *CmdError) Unwrap() error { return e.Err }

func (e *CmdError) Error() string {
	var why string
	switch {
	case errors.Is(e.Err, context.DeadlineExceeded):
		why = "zaman aşımı, komut durduruldu"
	case errors.Is(e.Err, context.Canceled):
		why = "iptal edildi"
	case errors.Is(e.Err, exec.ErrNotFound):
		why = "komut bulunamadı (PATH'te yok)"
	default:
		why = e.Err.Error()
	}
	return fmt.Sprintf("%s: %s", e.Cmd, why)
}

// Cmdline log ve anahtar için okunabilir komut satırı üretir.
func Cmdline(name string, args ...string) string {
	return strings.TrimSpace(name + " " + strings.Join(args, " "))
}
