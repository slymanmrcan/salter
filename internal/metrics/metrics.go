// Package metrics süreç ve sistem CPU/RAM değerlerini gopsutil ile ölçer.
// CPU yüzdesi iki örnek arasındaki farktan hesaplanır; ilk örnekte 0'dır.
package metrics

import (
	"context"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/process"
	"github.com/slymanmrcan/salter/internal/provider"
)

type Proc struct {
	CPU      float64 // yüzde; tek çekirdek tam dolu = 100
	MemBytes uint64  // RSS
}

type System struct {
	CPU      float64 `json:"cpu"` // tüm çekirdeklerin ortalaması, 0-100
	MemUsed  uint64  `json:"mem_used"`
	MemTotal uint64  `json:"mem_total"`
}

type cpuSample struct {
	total float64 // user+system saniye
	at    time.Time
}

// Sampler önceki örnekleri hatırlar; TUI'de her yenilemede aynı Sampler kullanılır.
type Sampler struct {
	mu      sync.Mutex
	prev    map[int32]cpuSample
	sysPrev *cpu.TimesStat
}

func NewSampler() *Sampler { return &Sampler{prev: map[int32]cpuSample{}} }

// Procs verilen PID'leri ölçer. Erişilemeyen (ör. root'a ait) süreçler atlanır.
func (s *Sampler) Procs(ctx context.Context, pids []int) map[int]Proc {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[int]Proc{}
	next := map[int32]cpuSample{}
	now := time.Now()
	for _, pid := range pids {
		if pid <= 0 {
			continue
		}
		p, err := process.NewProcessWithContext(ctx, int32(pid))
		if err != nil {
			continue
		}
		var r Proc
		if mi, err := p.MemoryInfoWithContext(ctx); err == nil {
			r.MemBytes = mi.RSS
		}
		if t, err := p.TimesWithContext(ctx); err == nil {
			total := t.User + t.System
			if old, ok := s.prev[int32(pid)]; ok {
				if dt := now.Sub(old.at).Seconds(); dt > 0 && total >= old.total {
					r.CPU = (total - old.total) / dt * 100
				}
			}
			next[int32(pid)] = cpuSample{total: total, at: now}
		}
		out[pid] = r
	}
	s.prev = next
	return out
}

// System toplam CPU ve RAM kullanımını döner.
func (s *Sampler) System(ctx context.Context) System {
	s.mu.Lock()
	defer s.mu.Unlock()
	var r System
	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		r.MemUsed, r.MemTotal = vm.Used, vm.Total
	}
	if ts, err := cpu.TimesWithContext(ctx, false); err == nil && len(ts) == 1 {
		cur := ts[0]
		if s.sysPrev != nil {
			busy := func(t *cpu.TimesStat) float64 { return t.User + t.System + t.Nice + t.Irq + t.Softirq + t.Steal }
			all := func(t *cpu.TimesStat) float64 { return busy(t) + t.Idle + t.Iowait }
			if d := all(&cur) - all(s.sysPrev); d > 0 {
				r.CPU = (busy(&cur) - busy(s.sysPrev)) / d * 100
			}
		}
		s.sysPrev = &cur
	}
	return r
}

// Fill gruplardaki PID'li öğelerin CPU/RAM alanlarını doldurur.
func (s *Sampler) Fill(ctx context.Context, groups []provider.Group) {
	var pids []int
	for _, g := range groups {
		for _, it := range g.Items {
			if it.PID > 0 {
				pids = append(pids, it.PID)
			}
		}
	}
	procs := s.Procs(ctx, pids)
	for gi := range groups {
		for ii := range groups[gi].Items {
			it := &groups[gi].Items[ii]
			if p, ok := procs[it.PID]; ok {
				it.CPU, it.MemBytes = p.CPU, p.MemBytes
			}
		}
	}
}
