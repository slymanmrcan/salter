package runner

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestExecErrorsAreTurkishAndUnwrap(t *testing.T) {
	_, err := Exec{}.Run(context.Background(), "salter-olmayan-komut-xyz")
	if !errors.Is(err, exec.ErrNotFound) || !strings.Contains(err.Error(), "komut bulunamadı") {
		t.Errorf("bulunamadı: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err = Exec{}.Run(ctx, "sleep", "5")
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "sleep 5: zaman aşımı") {
		t.Errorf("zaman aşımı: %v", err)
	}
}

func TestExecNonZeroExitIsNotAnError(t *testing.T) {
	res, err := Exec{}.Run(context.Background(), "sh", "-c", "exit 3")
	if err != nil || res.ExitCode != 3 {
		t.Errorf("res=%+v err=%v", res, err)
	}
}
