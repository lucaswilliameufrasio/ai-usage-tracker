package store

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"ai-usage-tracker/internal/contract"
)

func TestUpgradeV7KeepsDeviceAndHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tracker.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	legacy := &Store{db: raw}
	defer legacy.Close()
	for _, migrate := range []func() error{
		legacy.migrateV1, legacy.migrateV2, legacy.migrateV3, legacy.migrateV4,
		legacy.migrateV5, legacy.migrateV6, legacy.migrateV7,
	} {
		if err := migrate(); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	sample := contract.Sample{
		SampleID: "sample-old", Provider: contract.ProviderClaude, CollectedAt: now,
		Windows: []contract.Window{
			{Name: "five_hour", Used: 42, Limit: 100, Unit: contract.UnitPercent, ResetsAt: now.Add(time.Hour)},
		},
	}
	payload, err := sample.Canonical()
	if err != nil {
		t.Fatal(err)
	}
	if err := legacy.Setup("operator", now); err != nil {
		t.Fatal(err)
	}
	if err := legacy.CreateEnrollment("code", "", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := legacy.Enroll("code", "device", "Notebook", "synthetic", now); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO samples(sample_id, device_id, provider, collected_at, received_at, payload_json)
		VALUES (?, 'device', ?, ?, ?, ?)`, sample.SampleID, sample.Provider, formatTime(now), formatTime(now), string(payload)); err != nil {
		t.Fatal(err)
	}
	before, err := legacy.Census()
	if err != nil || before.UserVersion != 7 || before.Samples != 1 {
		t.Fatalf("fixture v7 inválida: %+v %v", before, err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}

	upgraded, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	after, err := upgraded.Census()
	before.UserVersion = 9
	if err != nil || after != before {
		t.Fatalf("censo depois da migração: %+v, esperado %+v (%v)", after, before, err)
	}
	device, err := upgraded.DeviceByTokenHash("synthetic")
	if err != nil || device.ID != "device" || device.WatchMinutes != 0 || device.WatchState != "" {
		t.Fatalf("dispositivo migrado: %+v %v", device, err)
	}
	records, err := upgraded.ListSamples(contract.ProviderClaude, time.Time{}, "", 10)
	if err != nil || len(records) != 1 || !contract.SameSample(records[0].Sample, sample) {
		t.Fatalf("histórico migrado: %+v %v", records, err)
	}
}

func TestSampleAndMonitoredContactCommitTogether(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "tracker.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	if err := db.CreateEnrollment("code", "", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := db.Enroll("code", "device", "Notebook", "synthetic", now); err != nil {
		t.Fatal(err)
	}
	if err := db.ConfigureWatch("device", "", true, 5, now); err != nil {
		t.Fatal(err)
	}
	sample := contract.Sample{
		SampleID: "sample-a", Provider: contract.ProviderClaude, CollectedAt: now,
		Windows: []contract.Window{
			{Name: "five_hour", Used: 90, Limit: 100, Unit: contract.UnitPercent, ResetsAt: now.Add(time.Hour)},
		},
	}
	if _, err := db.db.Exec(`CREATE TRIGGER reject_contact BEFORE UPDATE OF last_contact ON devices
		BEGIN SELECT RAISE(FAIL, 'synthetic contact failure'); END`); err != nil {
		t.Fatal(err)
	}
	if created, err := db.InsertSample("device", sample, now.Add(time.Minute)); err == nil || created {
		t.Fatalf("amostra confirmada apesar da falha de contato: %v %v", created, err)
	}
	if count, err := db.CountSamples(); err != nil || count != 0 {
		t.Fatalf("amostras após rollback: %d %v", count, err)
	}
	if _, err := db.db.Exec(`DROP TRIGGER reject_contact`); err != nil {
		t.Fatal(err)
	}
	if created, err := db.InsertSample("device", sample, now.Add(2*time.Minute)); err != nil || !created {
		t.Fatalf("retry não reabriu a ingestão: %v %v", created, err)
	}
	changes, err := db.WatchChanges(now.Add(6 * time.Minute))
	if err != nil || len(changes) != 0 {
		t.Fatalf("último contato não foi atualizado: %+v %v", changes, err)
	}
}
