package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"ai-usage-tracker/internal/collect"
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

// Com a fila tomada por itens bloqueados, o primeiro envio termina sem erro,
// mas o lote novo ainda não cabe e MergeNewest descarta uma observação. O
// resultado precisa reportar esse descarte, mesmo sem erro de envio.
func TestBlockedQueueReportsDropsAfterASuccessfulPass(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queue.json")
	items := make([]spool.Item, spool.MaxItems-1)
	for i := range items {
		items[i] = spool.Item{Kind: spool.KindSample, State: spool.StateBlocked, Body: json.RawMessage(fmt.Sprintf(`{"sample_id":"blocked-%d","provider":"claude"}`, i))}
	}
	if err := spool.Save(path, items); err != nil {
		t.Fatal(err)
	}
	if _, err := spool.Bind(path, "http://127.0.0.1:1", "token", true); err != nil {
		t.Fatal(err)
	}
	cfg := Config{
		API:        "http://127.0.0.1:1",
		Token:      "token",
		SpoolPath:  path,
		ClaudeFile: filepath.Join(t.TempDir(), "absent"),
		CodexDir:   filepath.Join(t.TempDir(), "absent"),
		Client:     &http.Client{Timeout: 300 * time.Millisecond},
	}
	result, err := Run(context.Background(), cfg)
	if err != nil {
		t.Fatalf("a fila bloqueada não deveria tentar envio: %v", err)
	}
	if result.Dropped != 1 || result.NotQueued != 0 {
		t.Fatalf("dropped %d not queued %d", result.Dropped, result.NotQueued)
	}
	left, err := spool.Load(path)
	if err != nil || len(left) != spool.MaxItems {
		t.Fatalf("fila %d %v", len(left), err)
	}
}

// Com a fila cheia e o envio falhando, uma identidade repetida no lote novo não
// pode perder a amostra atual: a cópia antiga dá lugar ao lote, mas a cópia
// recém-coletada precisa continuar na fila.
func TestFullQueueKeepsTheFreshCopyOfARepeatedIdentity(t *testing.T) {
	source := filepath.Join("..", "..", "fixtures", "synthetic", "claude-cache.json")
	now := time.Date(2026, 10, 29, 16, 0, 0, 0, time.UTC)
	batch, err := collect.Read(collect.Request{ClaudeFile: source, Now: now})
	if err != nil || len(batch.Samples) != 1 {
		t.Fatalf("amostra sintética: %v %#v", err, batch)
	}
	body, err := batch.Samples[0].Canonical()
	if err != nil {
		t.Fatal(err)
	}
	repeated := spool.Identity(spool.Item{Body: body})
	if repeated == "" {
		t.Fatal("identidade vazia")
	}
	path := filepath.Join(t.TempDir(), "queue.json")
	items := make([]spool.Item, spool.MaxItems)
	items[0] = spool.Item{Kind: spool.KindSample, State: spool.StatePending, Body: json.RawMessage(fmt.Sprintf(`{"sample_id":%q,"provider":"claude"}`, repeated))}
	for i := 1; i < len(items); i++ {
		items[i] = spool.Item{Kind: spool.KindSample, State: spool.StatePending, Body: json.RawMessage(fmt.Sprintf(`{"sample_id":"old-%d","provider":"claude"}`, i))}
	}
	if err := spool.Save(path, items); err != nil {
		t.Fatal(err)
	}
	if _, err := spool.Bind(path, "http://127.0.0.1:1", "token", true); err != nil {
		t.Fatal(err)
	}
	cfg := Config{
		API:        "http://127.0.0.1:1",
		Token:      "token",
		SpoolPath:  path,
		Now:        now,
		ClaudeFile: source,
		CodexDir:   filepath.Join(t.TempDir(), "absent"),
		Client:     &http.Client{Timeout: 300 * time.Millisecond},
	}
	result, err := Run(context.Background(), cfg)
	if err == nil {
		t.Fatal("o envio deveria falhar")
	}
	if result.Dropped != 1 {
		t.Fatalf("dropped %d", result.Dropped)
	}
	left, err := spool.Load(path)
	if err != nil || len(left) != spool.MaxItems {
		t.Fatalf("fila %d %v", len(left), err)
	}
	seen := map[string]bool{}
	fresh := false
	for _, item := range left {
		id := spool.Identity(item)
		seen[id] = true
		if id == repeated && item.QueuedAt.Equal(now) {
			fresh = true
		}
	}
	if !seen[repeated] {
		t.Fatal("a identidade repetida sumiu da fila")
	}
	if !fresh {
		t.Fatal("a cópia recém-coletada não ficou na fila")
	}
	if seen["old-1"] {
		t.Fatal("o lote novo não abriu espaço na fila")
	}
}

// Com o servidor fora do ar e a fila cheia, a amostra recente vale mais que a
// antiga: o lote novo entra e a pendência mais velha sai.
func TestFullQueueKeepsTheNewestWhenTheSendFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queue.json")
	items := make([]spool.Item, spool.MaxItems)
	for i := range items {
		items[i] = spool.Item{Kind: spool.KindSample, State: spool.StatePending, Body: json.RawMessage(fmt.Sprintf(`{"sample_id":"old-%d","provider":"claude"}`, i))}
	}
	if err := spool.Save(path, items); err != nil {
		t.Fatal(err)
	}
	if _, err := spool.Bind(path, "http://127.0.0.1:1", "token", true); err != nil {
		t.Fatal(err)
	}
	cfg := Config{
		API:        "http://127.0.0.1:1",
		Token:      "token",
		SpoolPath:  path,
		ClaudeFile: filepath.Join(t.TempDir(), "absent"),
		Client:     &http.Client{Timeout: 300 * time.Millisecond},
	}
	result, err := Run(context.Background(), cfg)
	if err == nil {
		t.Fatal("o envio deveria falhar")
	}
	if result.Dropped != 1 || result.NotQueued != 0 {
		t.Fatalf("dropped %d not queued %d", result.Dropped, result.NotQueued)
	}
	left, err := spool.Load(path)
	if err != nil || len(left) != spool.MaxItems {
		t.Fatalf("fila %d %v", len(left), err)
	}
	seen := map[string]bool{}
	for _, item := range left {
		seen[spool.Identity(item)] = true
	}
	if seen["old-0"] {
		t.Fatal("a pendência mais antiga ficou na fila")
	}
	if !seen["old-1"] {
		t.Fatal("mais de uma pendência antiga foi descartada")
	}
	if left[len(left)-1].Kind != spool.KindReport {
		t.Fatal("a observação nova não foi enfileirada")
	}
}
