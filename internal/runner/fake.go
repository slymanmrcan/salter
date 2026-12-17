package runner

import (
	"context"
	"fmt"
	"os/exec"
	"sync"
)

// Fake testlerde kullanılır: komut satırı → sonuç eşlemesi tutar ve
// çağrıları kaydeder. Tanımsız bir komut hata döner.
type Fake struct {
	mu      sync.Mutex
	Results map[string]Result
	Errors  map[string]error
	Missing map[string]bool // LookPath'te bulunamayacak araçlar
	Calls   []string
}

func NewFake() *Fake {
	return &Fake{Results: map[string]Result{}, Errors: map[string]error{}, Missing: map[string]bool{}}
}

// Set bir komut satırı için stdout'u ve çıkış kodunu tanımlar.
func (f *Fake) Set(cmdline string, stdout string, exitCode int) {
	f.Results[cmdline] = Result{Stdout: []byte(stdout), ExitCode: exitCode}
}

func (f *Fake) LookPath(name string) (string, error) {
	if f.Missing[name] {
		return "", exec.ErrNotFound
	}
	return "/fake/bin/" + name, nil
}

func (f *Fake) Run(_ context.Context, name string, args ...string) (Result, error) {
	key := Cmdline(name, args...)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, key)
	if err, ok := f.Errors[key]; ok {
		return Result{}, err
	}
	if r, ok := f.Results[key]; ok {
		return r, nil
	}
	return Result{}, fmt.Errorf("fake: tanımsız komut %q", key)
}
