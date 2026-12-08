package spool

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
)

func sampleItem(id string, state string) Item {
	return Item{Kind: KindSample, State: state, Body: json.RawMessage(fmt.Sprintf(`{"sample_id":%q,"provider":"claude"}`, id))}
}

func saveQueue(t *testing.T, path string, items []Item) {
	t.Helper()
	if err := Save(path, items); err != nil {
		t.Fatal(err)
	}
}

func identities(items []Item) map[string]struct{} {
	out := map[string]struct{}{}
	for _, item := range items {
		out[Identity(item)] = struct{}{}
	}
	return out
}

func TestMergeNewestDropsTheOldestPending(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queue.json")
	items := make([]Item, MaxItems)
	for i := range items {
		items[i] = sampleItem(fmt.Sprintf("old-%d", i), StatePending)
	}
	saveQueue(t, path, items)

	merged, dropped, err := MergeNewest(path, []Item{sampleItem("new", StatePending)})
	if err != nil {
		t.Fatal(err)
	}
	if dropped != 1 || len(merged) != MaxItems {
		t.Fatalf("dropped %d, itens %d", dropped, len(merged))
	}
	seen := identities(merged)
	if _, ok := seen["old-0"]; ok {
		t.Fatal("a observação mais antiga continuou na fila")
	}
	if _, ok := seen["new"]; !ok {
		t.Fatal("a observação nova não entrou na fila")
	}
	if _, ok := seen["old-1"]; !ok {
		t.Fatal("a segunda mais antiga foi descartada no lugar da primeira")
	}
}

func TestMergeNewestKeepsRejectedHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queue.json")
	var items []Item
	for i := 0; i < MaxItems; i++ {
		items = append(items, sampleItem(fmt.Sprintf("rejected-%d", i), StateRejected))
	}
	for i := 0; i < MaxItems; i++ {
		items = append(items, sampleItem(fmt.Sprintf("pending-%d", i), StatePending))
	}
	saveQueue(t, path, items)

	merged, dropped, err := MergeNewest(path, []Item{sampleItem("new", StatePending)})
	if err != nil {
		t.Fatal(err)
	}
	if dropped != 1 {
		t.Fatalf("dropped %d", dropped)
	}
	rejected := 0
	for _, item := range merged {
		if item.State == StateRejected {
			rejected++
		}
	}
	if rejected != MaxItems {
		t.Fatalf("histórico de rejeitadas mudou: %d", rejected)
	}
}

func TestMergeNewestRefusesWhenOnlyBlockedRemain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queue.json")
	items := make([]Item, MaxItems)
	for i := range items {
		items[i] = sampleItem(fmt.Sprintf("blocked-%d", i), StateBlocked)
	}
	saveQueue(t, path, items)

	if _, _, err := MergeNewest(path, []Item{sampleItem("new", StatePending)}); err == nil {
		t.Fatal("fila bloqueada aceitou observação nova")
	}
	left, err := Load(path)
	if err != nil || len(left) != MaxItems {
		t.Fatalf("fila bloqueada mudou: %d %v", len(left), err)
	}
	if _, ok := identities(left)["new"]; ok {
		t.Fatal("observação nova entrou numa fila bloqueada")
	}
}
