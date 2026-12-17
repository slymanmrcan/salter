package provider

import (
	"context"
	"strings"

	"github.com/slymanmrcan/salter/internal/runner"
)

// OrbStack tüm OrbStack servisini tek öğe olarak gösterir. orbctl yoksa devre dışıdır.
type OrbStack struct{ R runner.Runner }

// orbStackBundleID apps provider'ın OrbStack'i ikinci kez göstermemesi için.
const orbStackBundleID = "dev.kdrag0n.MacVirt"

func (o *OrbStack) Name() string { return SourceOrbStack }

func (o *OrbStack) Available(context.Context) bool {
	_, err := o.R.LookPath("orbctl")
	return err == nil
}

func (o *OrbStack) List(ctx context.Context) ([]Item, error) {
	res, err := o.R.Run(ctx, "orbctl", "status")
	if err != nil {
		return nil, err
	}
	it := Item{ID: SourceOrbStack, Name: "orbstack", Source: SourceOrbStack, Label: orbStackBundleID}
	it.State, it.Note = parseOrbStatus(string(res.Stdout), res.ExitCode)
	return []Item{it}, nil
}

// parseOrbStatus: orbctl status çıkış kodu 0=Running, 1=Stopped, 2=Starting.
// Önce metne bakılır, tanınmazsa çıkış koduna düşülür.
func parseOrbStatus(out string, exit int) (State, string) {
	switch strings.ToLower(strings.TrimSpace(out)) {
	case "running":
		return Running, ""
	case "stopped":
		return Stopped, ""
	case "starting":
		return Loaded, "başlıyor"
	}
	switch exit {
	case 0:
		return Running, ""
	case 1:
		return Stopped, ""
	case 2:
		return Loaded, "başlıyor"
	}
	return Unknown, "orbctl status: " + firstLine([]byte(out))
}
