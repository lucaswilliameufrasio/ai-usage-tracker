package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"ai-usage-tracker/internal/agent"
	"ai-usage-tracker/internal/spool"
)

const (
	repeatEvery      = 5 * time.Minute
	passBudget       = 40 * time.Second
	updateInterval   = 6 * time.Hour
	updateRetryDelay = 30 * time.Minute
)

var errToken = errors.New("token unreadable")

var applyUpdate = agent.ApplyUpdate

func executeLoop(file agent.File) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(runConfigured(ctx, file))
}

func runConfigured(ctx context.Context, file agent.File) int {
	// A known legacy queue needs operator confirmation before any work starts.
	// Run still checks ownership when binding the queue for each send.
	if unknown, err := spool.NeedsLegacyOwner(file.Spool, file.API); err == nil && unknown {
		return report(agent.Result{}, spool.ErrUnowned)
	}
	fmt.Fprintln(os.Stderr, "the agent repeats every 5 minutes; Ctrl+C waits for the current send and keeps the queue")
	return runPasses(ctx, repeatEvery, passBudget, passWithUpdate(ctx, file, time.Now, func(sendCtx context.Context) (agent.Result, error) {
		return runFile(sendCtx, file, false)
	}), waitInterruptible)
}

func passWithUpdate(signalCtx context.Context, file agent.File, now func() time.Time, send func(context.Context) (agent.Result, error)) func(context.Context) (agent.Result, error) {
	var nextUpdate time.Time
	return func(sendCtx context.Context) (agent.Result, error) {
		if file.AutoUpdate && !now().Before(nextUpdate) {
			updateCtx, cancel := context.WithTimeout(signalCtx, 30*time.Second)
			err := applyUpdate(updateCtx, agent.UpdateOptions{CurrentVersion: agent.Version})
			cancel()
			if signalCtx.Err() != nil {
				return agent.Result{}, nil
			}
			if err != nil {
				fmt.Fprintln(os.Stderr, "update skipped; the send continues")
				nextUpdate = now().Add(updateRetryDelay)
			} else {
				nextUpdate = now().Add(updateInterval)
			}
		}
		return send(sendCtx)
	}
}

func runPasses(ctx context.Context, interval time.Duration, budget time.Duration, pass func(context.Context) (agent.Result, error), wait func(context.Context, time.Duration) bool) int {
	for {
		if ctx.Err() != nil {
			return 0
		}
		passCtx, cancel := context.WithTimeout(context.Background(), budget)
		result, err := pass(passCtx)
		cancel()
		code := report(result, err)
		if result.Blocked || errors.Is(err, errToken) {
			return code
		}
		if errors.Is(err, spool.ErrUnowned) {
			return code
		}
		if ctx.Err() != nil {
			if err != nil {
				return 1
			}
			return 0
		}
		if !wait(ctx, interval) {
			return 0
		}
	}
}

func waitInterruptible(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
