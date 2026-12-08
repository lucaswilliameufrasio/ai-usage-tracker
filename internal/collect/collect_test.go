package collect

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ai-usage-tracker/internal/contract"
)

func TestSyntheticFixturesOmitPrivateFields(t *testing.T) {
	root := filepath.Join("..", "..", "fixtures", "synthetic")
	now := time.Date(2026, 10, 29, 16, 0, 0, 0, time.UTC)
	batch, err := Read(Request{
		ClaudeFile: filepath.Join(root, "claude-cache.json"),
		CodexDir:   filepath.Join(root, "codex"),
		Now:        now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Samples) != 2 || len(batch.Reports) != 0 {
		t.Fatalf("samples %d reports %d", len(batch.Samples), len(batch.Reports))
	}
	raw, err := json.Marshal(batch)
	if err != nil {
		t.Fatal(err)
	}
	for _, canary := range []string{"CANARY_PROMPT", "CANARY_TOKEN", "acct_canary_uuid", "/home/canary/secret-project"} {
		if strings.Contains(string(raw), canary) {
			t.Fatalf("canário vazou: %s", canary)
		}
	}
	byProvider := map[string]int{}
	for _, sample := range batch.Samples {
		byProvider[sample.Provider] = len(sample.Windows)
		if sample.SampleID == "" {
			t.Fatal("amostra sem id")
		}
	}
	if byProvider["claude"] != 2 || byProvider["codex"] != 2 {
		t.Fatalf("janelas %#v", byProvider)
	}
}

func TestStatuslineAndMissingLimits(t *testing.T) {
	root := filepath.Join("..", "..", "fixtures", "synthetic")
	now := time.Date(2026, 10, 29, 16, 0, 0, 0, time.UTC)
	batch, err := Read(Request{ClaudeFile: filepath.Join(root, "claude-statusline.json"), Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Samples) != 1 || batch.Samples[0].Windows[0].Used != 23.5 {
		t.Fatalf("%#v", batch.Samples)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "empty.json"), []byte(`{"cachedUsageUtilization":{"utilization":{}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	batch, err = Read(Request{ClaudeFile: filepath.Join(dir, "empty.json"), Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Reports) != 1 || batch.Reports[0].ReasonCode != "LIMITS_ABSENT" {
		t.Fatalf("%#v", batch.Reports)
	}
}

func TestSameSnapshotKeepsIdentity(t *testing.T) {
	root := filepath.Join("..", "..", "fixtures", "synthetic")
	now := time.Date(2026, 10, 29, 16, 0, 0, 0, time.UTC)
	first, err := Read(Request{ClaudeFile: filepath.Join(root, "claude-cache.json"), Now: now})
	if err != nil {
		t.Fatal(err)
	}
	second, err := Read(Request{ClaudeFile: filepath.Join(root, "claude-cache.json"), Now: now.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if first.Samples[0].SampleID != second.Samples[0].SampleID {
		t.Fatal("releitura do mesmo cache mudou o id")
	}
}

func TestCodexKeepsOlderLimitsWhenANewerSessionHasNone(t *testing.T) {
	root := t.TempDir()
	older := filepath.Join(root, "2026", "09", "20")
	newer := filepath.Join(root, "2026", "10", "28")
	if err := os.MkdirAll(older, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(newer, 0o700); err != nil {
		t.Fatal(err)
	}
	limits := []byte(`{"timestamp":"2026-09-20T15:00:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"plan_type":"pro","primary":{"used_percent":25,"window_minutes":300,"resets_at":1761751800},"secondary":{"used_percent":12,"window_minutes":10080,"resets_at":1762354800}}}}` + "\n")
	if err := os.WriteFile(filepath.Join(older, "rollout-old.jsonl"), limits, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(newer, "rollout-new.jsonl"), []byte(`{"timestamp":"2026-10-28T12:00:00Z","type":"session_meta","payload":{"type":"session_meta"}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "auth.json"), []byte("CANARY_TOKEN"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Date(2026, 9, 20, 15, 0, 0, 0, time.UTC)
	newTime := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(older, "rollout-old.jsonl"), oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(newer, "rollout-new.jsonl"), newTime, newTime); err != nil {
		t.Fatal(err)
	}
	batch, err := Read(Request{CodexDir: root, Now: time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Samples) != 1 || len(batch.Reports) != 0 {
		t.Fatalf("samples %d reports %d", len(batch.Samples), len(batch.Reports))
	}
	observed := batch.Samples[0].SourceObservedAt
	if observed == nil || !observed.Equal(oldTime) {
		t.Fatal("a sessão nova sem limite escondeu a observação anterior")
	}
	raw, err := json.Marshal(batch)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "CANARY_TOKEN") {
		t.Fatal("arquivo ao lado do rollout entrou na amostra")
	}
}

func TestOversizedRolloutLineIsUnreadable(t *testing.T) {
	dir := t.TempDir()
	line := codexLimitLine("2026-10-01T10:00:00Z")
	line = append(line, []byte(`{"rate_limits":{"plan_type":"pro"},"pad":"`)...)
	line = append(line, bytes.Repeat([]byte("a"), (2<<20)+8)...)
	line = append(line, []byte("\"}\n")...)
	line = append(line, codexLimitLine("2026-10-29T10:00:00Z")...)
	if err := os.WriteFile(filepath.Join(dir, "rollout-huge.jsonl"), line, 0o600); err != nil {
		t.Fatal(err)
	}
	batch, err := Read(Request{CodexDir: dir, Now: time.Date(2026, 10, 29, 16, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Samples) != 0 || len(batch.Reports) != 1 {
		t.Fatalf("samples %d reports %d", len(batch.Samples), len(batch.Reports))
	}
	if batch.Reports[0].ReasonCode != contract.ReasonSourceUnreadable {
		t.Fatalf("reason %s", batch.Reports[0].ReasonCode)
	}
}

func TestCodexReadsTheNewestSnapshotInALargeRollout(t *testing.T) {
	dir := t.TempDir()
	body := append([]byte{}, codexLimitLine("2026-10-01T10:00:00Z")...)
	body = append(body, bytes.Repeat([]byte(`{"timestamp":"2026-10-02T10:00:00Z","type":"event_msg","payload":{"type":"token_count"}}`+"\n"), 24_000)...)
	body = append(body, codexLimitLine("2026-10-29T10:00:00Z")...)
	path := filepath.Join(dir, "rollout-large.jsonl")
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	assertCodexObserved(t, dir, "2026-10-29T10:00:00Z")
}

func TestCodexReadsASnapshotNearTheStartOfALargeRollout(t *testing.T) {
	dir := t.TempDir()
	body := append([]byte{}, codexLimitLine("2026-10-01T10:00:00Z")...)
	body = append(body, bytes.Repeat([]byte(`{"timestamp":"2026-10-02T10:00:00Z","type":"event_msg","payload":{"type":"token_count"}}`+"\n"), 24_000)...)
	if err := os.WriteFile(filepath.Join(dir, "rollout-old.jsonl"), body, 0o600); err != nil {
		t.Fatal(err)
	}
	assertCodexObserved(t, dir, "2026-10-01T10:00:00Z")
}

func TestCodexNullLimitsDoNotEraseAnEarlierSnapshot(t *testing.T) {
	dir := t.TempDir()
	body := append([]byte{}, codexLimitLine("2026-10-01T10:00:00Z")...)
	body = append(body, bytes.Repeat([]byte(`{"timestamp":"2026-10-02T10:00:00Z","type":"event_msg","payload":{"type":"token_count"}}`+"\n"), 24_000)...)
	body = append(body, []byte(`{"timestamp":"2026-10-03T10:00:00Z","rate_limits":null}`+"\n")...)
	if err := os.WriteFile(filepath.Join(dir, "rollout-null.jsonl"), body, 0o600); err != nil {
		t.Fatal(err)
	}
	assertCodexObserved(t, dir, "2026-10-01T10:00:00Z")
}

func TestCodexChoosesNewestObservationRegardlessOfFileModificationTime(t *testing.T) {
	dir := t.TempDir()
	newer := filepath.Join(dir, "rollout-newer.jsonl")
	older := filepath.Join(dir, "rollout-older.jsonl")
	if err := os.WriteFile(newer, codexLimitLine("2026-10-29T10:00:00Z"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(older, codexLimitLine("2026-10-30T10:00:00Z"), 0o600); err != nil {
		t.Fatal(err)
	}
	newTime := time.Date(2026, 10, 29, 10, 0, 0, 0, time.UTC)
	oldTime := time.Date(2026, 10, 28, 10, 0, 0, 0, time.UTC)
	if err := os.Chtimes(newer, newTime, newTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(older, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	assertCodexObserved(t, dir, "2026-10-30T10:00:00Z")
}

func TestCodexInvalidatesCacheWhenRolloutIsReplaced(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rollout-cache.jsonl")
	first := codexLimitLine("2026-10-01T10:00:00Z")
	if err := os.WriteFile(path, first, 0o600); err != nil {
		t.Fatal(err)
	}
	mod := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
	assertCodexObserved(t, dir, "2026-10-01T10:00:00Z")

	second := codexLimitLine("2026-10-05T10:00:00Z")
	if len(second) != len(first) {
		t.Fatal("os fixtures precisam ter o mesmo tamanho")
	}
	replacement := filepath.Join(dir, "replacement.tmp")
	if err := os.WriteFile(replacement, second, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(replacement, mod, mod); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	assertCodexObserved(t, dir, "2026-10-05T10:00:00Z")
}

func TestCodexCacheExpiresWithUnchangedMetadata(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	cache := codexSnapshotCache{entries: make(map[string]codexCacheEntry)}
	now := time.Now()
	cache.store(path, info, now, codexSnapshot{}, "absent")
	if _, _, ok := cache.load(path, info, now.Add(codexCacheTTL-time.Second)); !ok {
		t.Fatal("unchanged rollout should be cached before expiry")
	}
	if _, _, ok := cache.load(path, info, now.Add(codexCacheTTL)); ok {
		t.Fatal("unchanged rollout should be read again at expiry")
	}
}

func codexLimitLine(timestamp string) []byte {
	return []byte(fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":"token_count","rate_limits":{"plan_type":"pro","primary":{"used_percent":25,"window_minutes":300,"resets_at":1761751800}}}}`+"\n", timestamp))
}

func assertCodexObserved(t *testing.T, dir string, want string) {
	t.Helper()
	batch, err := Read(Request{CodexDir: dir, Now: time.Date(2026, 10, 31, 12, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Samples) != 1 || len(batch.Reports) != 0 {
		t.Fatalf("samples %d reports %d", len(batch.Samples), len(batch.Reports))
	}
	observed := batch.Samples[0].SourceObservedAt
	wantTime, err := time.Parse(time.RFC3339, want)
	if err != nil {
		t.Fatal(err)
	}
	if observed == nil || !observed.Equal(wantTime) {
		t.Fatalf("observed %v, want %s", observed, want)
	}
}
