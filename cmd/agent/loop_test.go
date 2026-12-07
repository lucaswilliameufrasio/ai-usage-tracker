package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ai-usage-tracker/internal/agent"
)

func TestConfiguredRunRefusesLegacyQueueBeforeUpdateOrCollection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spool.json")
	legacy := []byte(`[{"kind":"sample","body":{"provider":"codex"}}]`)
	if err := os.WriteFile(path, legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	previous := applyUpdate
	applyUpdate = func(context.Context, agent.UpdateOptions) error {
		t.Fatal("checked for updates before refusing the legacy queue")
		return nil
	}
	t.Cleanup(func() { applyUpdate = previous })

	// The missing token file would cause a different exit if collection started.
	code := runConfigured(context.Background(), agent.File{Spool: path, AutoUpdate: true})
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, legacy) {
		t.Fatalf("legacy queue changed: %v", err)
	}
	if _, err := os.Stat(path + ".owner"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("legacy queue ownership changed: %v", err)
	}
}

func TestUpdateFailureStillSends(t *testing.T) {
	previous := applyUpdate
	applyUpdate = func(context.Context, agent.UpdateOptions) error {
		return errors.New("checksum")
	}
	t.Cleanup(func() { applyUpdate = previous })
	sent := false
	code := runPasses(context.Background(), time.Hour, time.Second, passWithUpdate(context.Background(), agent.File{AutoUpdate: true}, func(context.Context) (agent.Result, error) {
		sent = true
		return agent.Result{Accepted: 1}, nil
	}), func(context.Context, time.Duration) bool {
		return false
	})
	if !sent || code != 0 {
		t.Fatalf("sent %v code %d", sent, code)
	}
}

func TestConfiguredLoopChecksForUpdatesOnlyOnce(t *testing.T) {
	updates := 0
	previous := applyUpdate
	applyUpdate = func(ctx context.Context, _ agent.UpdateOptions) error {
		updates++
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 30*time.Second {
			t.Fatal("update should have a deadline of at most 30 seconds")
		}
		return errors.New("release lookup failed")
	}
	t.Cleanup(func() { applyUpdate = previous })
	sends := 0
	ctx := context.Background()
	pass := passWithUpdate(ctx, agent.File{AutoUpdate: true}, func(context.Context) (agent.Result, error) {
		sends++
		return agent.Result{}, nil
	})
	code := runPasses(ctx, time.Hour, time.Second, pass, func(context.Context, time.Duration) bool {
		return sends < 2
	})
	if code != 0 || sends != 2 || updates != 1 {
		t.Fatalf("exit code = %d, sends = %d, updates = %d; want 0, 2, 1", code, sends, updates)
	}
}

func TestUpdateSignalSkipsTheSend(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	previous := applyUpdate
	applyUpdate = func(updateCtx context.Context, _ agent.UpdateOptions) error {
		cancel()
		<-updateCtx.Done()
		return updateCtx.Err()
	}
	t.Cleanup(func() { applyUpdate = previous })
	sent := false
	code := runPasses(ctx, time.Hour, time.Second, passWithUpdate(ctx, agent.File{AutoUpdate: true}, func(context.Context) (agent.Result, error) {
		sent = true
		return agent.Result{}, nil
	}), func(context.Context, time.Duration) bool {
		t.Fatal("não espera outra passagem")
		return false
	})
	if sent || code != 0 {
		t.Fatalf("sent %v code %d", sent, code)
	}
}

func TestDisabledUpdateDoesNotRun(t *testing.T) {
	previous := applyUpdate
	applyUpdate = func(context.Context, agent.UpdateOptions) error {
		t.Fatal("atualizou desligado")
		return nil
	}
	t.Cleanup(func() { applyUpdate = previous })
	code := runPasses(context.Background(), time.Hour, time.Second, passWithUpdate(context.Background(), agent.File{}, func(context.Context) (agent.Result, error) {
		return agent.Result{Accepted: 1}, nil
	}), func(context.Context, time.Duration) bool {
		return false
	})
	if code != 0 {
		t.Fatal(code)
	}
}

func TestRunPassesLetsTheCurrentSendFinish(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	finished := false
	code := runPasses(ctx, time.Hour, time.Second, func(passCtx context.Context) (agent.Result, error) {
		cancel()
		if passCtx.Err() != nil {
			t.Fatal("o envio atual foi cancelado junto com o sinal")
		}
		finished = true
		return agent.Result{Accepted: 1}, nil
	}, func(context.Context, time.Duration) bool {
		t.Fatal("não espera outra passagem")
		return false
	})
	if !finished || code != 0 {
		t.Fatalf("finished %v code %d", finished, code)
	}
}

func TestRunPassesRetriesUntilThePauseIsInterrupted(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	code := runPasses(ctx, time.Hour, time.Second, func(context.Context) (agent.Result, error) {
		calls++
		return agent.Result{Pending: 1}, errors.New("rede")
	}, func(context.Context, time.Duration) bool {
		cancel()
		return false
	})
	if calls != 1 || code != 0 {
		t.Fatalf("calls %d code %d", calls, code)
	}
}

func TestRunPassesStopsWhenTheSignalArrivesDuringTheSend(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	code := runPasses(ctx, time.Millisecond, time.Second, func(context.Context) (agent.Result, error) {
		calls++
		if calls == 2 {
			cancel()
		}
		return agent.Result{}, errors.New("rede")
	}, waitInterruptible)
	if calls != 2 || code != 1 {
		t.Fatalf("calls %d code %d", calls, code)
	}
}

func TestRunPassesDoesNotRetryARevokedDevice(t *testing.T) {
	calls := 0
	code := runPasses(context.Background(), time.Hour, time.Second, func(context.Context) (agent.Result, error) {
		calls++
		return agent.Result{Blocked: true}, nil
	}, func(context.Context, time.Duration) bool {
		t.Fatal("não espera")
		return false
	})
	if calls != 1 || code != 3 {
		t.Fatalf("calls %d code %d", calls, code)
	}
}

func TestRunPassesCancelsAStuckSend(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sawCancel := false
	code := runPasses(ctx, time.Hour, 20*time.Millisecond, func(passCtx context.Context) (agent.Result, error) {
		<-passCtx.Done()
		sawCancel = true
		return agent.Result{Pending: 1}, errors.New("prazo")
	}, func(context.Context, time.Duration) bool {
		cancel()
		return false
	})
	if !sawCancel || code != 0 {
		t.Fatalf("cancel %v code %d", sawCancel, code)
	}
}

func TestRunPassesStopsOnAnUnreadableToken(t *testing.T) {
	calls := 0
	code := runPasses(context.Background(), time.Hour, time.Second, func(context.Context) (agent.Result, error) {
		calls++
		return agent.Result{}, errToken
	}, func(context.Context, time.Duration) bool {
		t.Fatal("não espera")
		return false
	})
	if calls != 1 || code != 1 {
		t.Fatalf("calls %d code %d", calls, code)
	}
}
