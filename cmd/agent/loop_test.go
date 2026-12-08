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
	var updateFinished time.Time
	applyUpdate = func(context.Context, agent.UpdateOptions) error {
		updateFinished = time.Now()
		return errors.New("checksum")
	}
	t.Cleanup(func() { applyUpdate = previous })
	sent := false
	const budget = time.Second
	ctx := context.Background()
	code := runPasses(ctx, time.Hour, budget, checkUpdates(ctx, agent.File{AutoUpdate: true}, time.Now), func(sendCtx context.Context) (agent.Result, error) {
		deadline, ok := sendCtx.Deadline()
		if !ok || updateFinished.IsZero() || deadline.Add(-budget).Before(updateFinished) {
			t.Fatal("send budget started before the update completed")
		}
		sent = true
		return agent.Result{Accepted: 1}, nil
	}, func(context.Context, time.Duration) bool {
		return false
	})
	if !sent || code != 0 {
		t.Fatalf("sent %v code %d", sent, code)
	}
}

func TestConfiguredLoopRetriesAndChecksForUpdatesPeriodically(t *testing.T) {
	updates := 0
	previous := applyUpdate
	applyUpdate = func(ctx context.Context, _ agent.UpdateOptions) error {
		updates++
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 30*time.Second {
			t.Fatal("update should have a deadline of at most 30 seconds")
		}
		if updates == 1 {
			return errors.New("release lookup failed")
		}
		return nil
	}
	t.Cleanup(func() { applyUpdate = previous })
	ctx := context.Background()
	start := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	now := start
	check := checkUpdates(ctx, agent.File{AutoUpdate: true}, func() time.Time { return now })
	for _, step := range []struct {
		elapsed time.Duration
		updates int
	}{
		{0, 1},
		{5 * time.Minute, 1},
		{30 * time.Minute, 2},
		{time.Hour, 2},
		{6*time.Hour + 30*time.Minute, 3},
	} {
		now = start.Add(step.elapsed)
		check()
		if updates != step.updates {
			t.Fatalf("at %s: updates = %d; want %d", step.elapsed, updates, step.updates)
		}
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
	code := runPasses(ctx, time.Hour, time.Second, checkUpdates(ctx, agent.File{AutoUpdate: true}, time.Now), func(context.Context) (agent.Result, error) {
		sent = true
		return agent.Result{}, nil
	}, func(context.Context, time.Duration) bool {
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
	ctx := context.Background()
	code := runPasses(ctx, time.Hour, time.Second, checkUpdates(ctx, agent.File{}, time.Now), func(context.Context) (agent.Result, error) {
		return agent.Result{Accepted: 1}, nil
	}, func(context.Context, time.Duration) bool {
		return false
	})
	if code != 0 {
		t.Fatal(code)
	}
}

func TestRunPassesLetsTheCurrentSendFinish(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	finished := false
	code := runPasses(ctx, time.Hour, time.Second, nil, func(passCtx context.Context) (agent.Result, error) {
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
	code := runPasses(ctx, time.Hour, time.Second, nil, func(context.Context) (agent.Result, error) {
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
	code := runPasses(ctx, time.Millisecond, time.Second, nil, func(context.Context) (agent.Result, error) {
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
	code := runPasses(context.Background(), time.Hour, time.Second, nil, func(context.Context) (agent.Result, error) {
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
	code := runPasses(ctx, time.Hour, 20*time.Millisecond, nil, func(passCtx context.Context) (agent.Result, error) {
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
	code := runPasses(context.Background(), time.Hour, time.Second, nil, func(context.Context) (agent.Result, error) {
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
