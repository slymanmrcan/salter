package runner

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
)

// Command çalıştırılacak tek bir dış komuttur (aç/kapa planlarında kullanılır).
type Command struct {
	Name string
	Args []string
}

func Cmd(name string, args ...string) Command { return Command{Name: name, Args: args} }

// String kullanıcıya gösterilecek, kabuğa yapıştırılabilir biçimdir.
func (c Command) String() string {
	parts := []string{c.Name}
	for _, a := range c.Args {
		parts = append(parts, shellQuote(a))
	}
	return strings.Join(parts, " ")
}

func shellQuote(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\n'\"\\$`!*?[]{}()<>|&;#~") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// DryRun hiçbir komutu çalıştırmaz: yalnızca kaydeder (ve W doluysa yazar),
// başarılı bir sonuç döner. --dry-run'da aç/kapa işlemleri bunu kullanır;
// listeleme her zaman gerçek (salt okunur) runner ile yapılır.
type DryRun struct {
	W     io.Writer
	mu    sync.Mutex
	Calls []string
}

func (d *DryRun) LookPath(name string) (string, error) { return name, nil }

func (d *DryRun) Run(_ context.Context, name string, args ...string) (Result, error) {
	line := Command{Name: name, Args: args}.String()
	d.mu.Lock()
	d.Calls = append(d.Calls, line)
	d.mu.Unlock()
	if d.W != nil {
		fmt.Fprintf(d.W, "[dry-run] %s\n", line)
	}
	return Result{}, nil
}
