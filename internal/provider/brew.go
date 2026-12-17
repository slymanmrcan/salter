package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/slymanmrcan/salter/internal/runner"
)

// Brew `brew services` ile yönetilen servisleri listeler.
type Brew struct{ R runner.Runner }

func (b *Brew) Name() string { return SourceBrew }

func (b *Brew) Available(context.Context) bool {
	_, err := b.R.LookPath("brew")
	return err == nil
}

func (b *Brew) List(ctx context.Context) ([]Item, error) {
	res, err := b.R.Run(ctx, "brew", "services", "info", "--all", "--json")
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		return nil, fmt.Errorf("brew services: çıkış %d: %s", res.ExitCode, firstLine(res.Stderr))
	}
	return parseBrewServices(res.Stdout)
}

type brewService struct {
	Name        string  `json:"name"`
	ServiceName string  `json:"service_name"`
	Status      string  `json:"status"`
	Running     bool    `json:"running"`
	Loaded      bool    `json:"loaded"`
	PID         *int    `json:"pid"`
	ExitCode    *int    `json:"exit_code"`
	User        *string `json:"user"`
	File        string  `json:"file"`
}

func parseBrewServices(data []byte) ([]Item, error) {
	var svcs []brewService
	if err := json.Unmarshal(data, &svcs); err != nil {
		return nil, fmt.Errorf("brew services JSON çözülemedi: %w", err)
	}
	items := make([]Item, 0, len(svcs))
	for _, s := range svcs {
		if s.Name == "" {
			continue
		}
		it := Item{
			ID:     SourceBrew + ":" + s.Name,
			Name:   s.Name,
			Source: SourceBrew,
			Label:  s.ServiceName,
			Path:   s.File,
		}
		if it.Label == "" {
			it.Label = "sh.brew." + s.Name
		}
		switch {
		case s.Running || s.Status == "started":
			it.State = Running
		case s.Status == "error":
			it.State = Failed
		case s.Loaded || s.Status == "scheduled":
			it.State = Loaded
		case s.Status == "none" || s.Status == "stopped" || s.Status == "":
			it.State = Stopped
		default:
			it.State = Unknown
			it.Note = "durum: " + s.Status
		}
		if s.PID != nil {
			it.PID = *s.PID
		}
		if s.ExitCode != nil && *s.ExitCode != 0 {
			it.Note = joinNote(it.Note, fmt.Sprintf("son çıkış %d", *s.ExitCode))
		}
		// root ile (sudo brew services) başlatılmış servisler sudo ister.
		if (s.User != nil && *s.User == "root") || strings.HasPrefix(s.File, "/Library/LaunchDaemons/") {
			it.NeedsSudo = true
		}
		items = append(items, it)
	}
	return items, nil
}
