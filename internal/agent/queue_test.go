package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"ai-usage-tracker/internal/spool"
)

func TestFullLegacyQueueStaysWithOriginalServerAndDrains(t *testing.T) {
	first, second := serveSamples(t), serveSamples(t)
	path := filepath.Join(t.TempDir(), "queue.json")
	items := make([]spool.Item, spool.MaxItems)
	for i := range items {
		items[i] = spool.Item{Kind: spool.KindSample, State: spool.StatePending, Body: json.RawMessage(fmt.Sprintf(`{"sample_id":"old-%d","provider":"claude"}`, i))}
	}
	if err := spool.Save(path, items); err != nil {
		t.Fatal(err)
	}
	if _, err := spool.Bind(path, first.URL, "original", false); !errors.Is(err, spool.ErrUnowned) {
		t.Fatalf("fila sem vínculo reutilizada: %v", err)
	}
	if _, err := spool.Bind(path, first.URL, "original", true); err != nil {
		t.Fatal(err)
	}
	cfg := Config{API: second.URL, Token: "new", SpoolPath: path, ClaudeFile: filepath.Join(t.TempDir(), "absent")}
	result, err := Run(context.Background(), cfg)
	if err != nil || result.Accepted != 1 || len(second.snapshot()) != 1 {
		t.Fatalf("new destination: %+v %v", result, err)
	}
	left, err := spool.Load(path)
	if err != nil || len(left) != spool.MaxItems {
		t.Fatal("legacy queue changed", err)
	}
	cfg.API = first.URL
	result, err = Run(context.Background(), cfg)
	if err != nil || result.Accepted != 1 || len(first.snapshot()) != 1 {
		t.Fatalf("nova credencial reutilizou a fila antiga: %+v %v", result, err)
	}
	cfg.Token = "original"
	result, err = Run(context.Background(), cfg)
	if err != nil || result.Accepted != 101 || len(first.snapshot()) != 102 {
		t.Fatalf("original destination: %+v %v", result, err)
	}
	left, err = spool.Load(path)
	if err != nil || len(left) != 0 {
		t.Fatal("queue did not drain", err)
	}
}

func TestRejectedItemsDoNotUseSendCapacity(t *testing.T) {
	server := serveSamples(t)
	path := filepath.Join(t.TempDir(), "queue.json")
	items := make([]spool.Item, spool.MaxItems)
	for i := range items {
		items[i] = spool.Item{Kind: spool.KindSample, State: spool.StateRejected, Body: json.RawMessage(fmt.Sprintf(`{"sample_id":"rejected-%d","provider":"claude"}`, i))}
	}
	if err := spool.Save(path, items); err != nil {
		t.Fatal(err)
	}
	result, err := Run(context.Background(), Config{API: server.URL, Token: "original", SpoolPath: path, AdoptQueue: true, ClaudeFile: filepath.Join(t.TempDir(), "absent")})
	if err != nil || result.Accepted != 1 || len(server.snapshot()) != 1 {
		t.Fatalf("rejeições bloquearam a coleta: %+v %v", result, err)
	}
	kept, err := spool.Load(path)
	if err != nil || len(kept) != len(items) {
		t.Fatalf("histórico de rejeições: %d %v", len(kept), err)
	}
}
