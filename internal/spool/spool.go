package spool

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

const MaxItems = 100
const maxRejected = 100

const (
	KindSample    = "sample"
	KindReport    = "report"
	StatePending  = "pending"
	StateBlocked  = "blocked_revoked"
	StateRejected = "rejected"
)

var ErrFull = errors.New("spool full")

type Item struct {
	Kind     string          `json:"kind"`
	State    string          `json:"state"`
	Body     json.RawMessage `json:"body"`
	QueuedAt time.Time       `json:"queued_at,omitzero"`
}

func Load(path string) ([]Item, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, nil
	}
	var items []Item
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	return items, nil
}

func Save(path string, items []Item) error {
	if items == nil {
		items = []Item{}
	}
	raw, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, "spool-*.json")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	_, writeErr := temp.Write(raw)
	closeErr := temp.Close()
	if writeErr != nil {
		_ = os.Remove(tempName)
		return writeErr
	}
	if closeErr != nil {
		_ = os.Remove(tempName)
		return closeErr
	}
	if err := os.Chmod(tempName, 0o600); err != nil {
		_ = os.Remove(tempName)
		return err
	}
	return os.Rename(tempName, path)
}

func Merge(path string, incoming []Item) ([]Item, error) {
	items, err := Load(path)
	if err != nil {
		return nil, err
	}
	seen := map[string]struct{}{}
	active := 0
	for _, item := range items {
		seen[Identity(item)] = struct{}{}
		if item.State != StateRejected {
			active++
		}
	}
	for _, item := range incoming {
		id := Identity(item)
		if _, ok := seen[id]; ok {
			continue
		}
		if active >= MaxItems {
			return nil, ErrFull
		}
		items = append(items, item)
		active++
		seen[id] = struct{}{}
	}
	if err := Save(path, items); err != nil {
		return nil, err
	}
	return items, nil
}

// MergeNewest keeps the newest observations when the queue reached its limit:
// the oldest pending items give way to the incoming batch, and an old pending
// copy of an identity in the batch is replaced by the fresh copy instead of
// surviving as the only copy. Rejected items stay outside the active limit, and
// blocked items are only dropped when no pending item is left.
func MergeNewest(path string, incoming []Item) ([]Item, int, error) {
	items, err := Load(path)
	if err != nil {
		return nil, 0, err
	}
	fresh := make(map[string]struct{}, len(incoming))
	for _, item := range incoming {
		if id := Identity(item); id != "" {
			fresh[id] = struct{}{}
		}
	}
	kept := make([]Item, 0, len(items))
	for _, item := range items {
		if item.State == StatePending {
			if _, ok := fresh[Identity(item)]; ok {
				continue
			}
		}
		kept = append(kept, item)
	}
	items = kept
	seen := map[string]struct{}{}
	active := 0
	for _, item := range items {
		seen[Identity(item)] = struct{}{}
		if item.State != StateRejected {
			active++
		}
	}
	dropped := 0
	for _, item := range incoming {
		id := Identity(item)
		if _, ok := seen[id]; ok {
			continue
		}
		if active >= MaxItems {
			index := -1
			for i, current := range items {
				if current.State == StatePending {
					index = i
					break
				}
			}
			if index < 0 {
				return nil, dropped, ErrFull
			}
			items = append(items[:index], items[index+1:]...)
			active--
			dropped++
		}
		items = append(items, item)
		active++
		seen[id] = struct{}{}
	}
	if err := Save(path, items); err != nil {
		return nil, dropped, err
	}
	return items, dropped, nil
}

// Keep a bounded history of terminal rejections, outside the active limit.
func TrimRejected(items []Item) []Item {
	rejected := 0
	for _, item := range items {
		if item.State == StateRejected {
			rejected++
		}
	}
	excess := rejected - maxRejected
	if excess <= 0 {
		return items
	}
	kept := items[:0]
	for _, item := range items {
		if item.State == StateRejected && excess > 0 {
			excess--
			continue
		}
		kept = append(kept, item)
	}
	return kept
}

func Identity(item Item) string {
	var probe struct {
		SampleID string `json:"sample_id"`
		ReportID string `json:"report_id"`
	}
	if err := json.Unmarshal(item.Body, &probe); err != nil {
		return ""
	}
	if probe.SampleID != "" {
		return probe.SampleID
	}
	return probe.ReportID
}

func HasBlocked(items []Item) bool {
	for _, item := range items {
		if item.State == StateBlocked {
			return true
		}
	}
	return false
}
