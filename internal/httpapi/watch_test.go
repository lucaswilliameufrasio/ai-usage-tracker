package httpapi

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestDeviceWatchOnlyNotifiesTransitions(t *testing.T) {
	db, server, push, now := openDelivery(t)
	server.Now = func() time.Time { return now }
	if err := db.CreateEnrollment("new", "", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := db.Enroll("new", "dvc_test", "Laptop", "token", now); err != nil {
		t.Fatal(err)
	}
	if err := db.ConfigureWatch("dvc_test", "", true, 10, now); err != nil {
		t.Fatal(err)
	}
	tick := func(want int) {
		t.Helper()
		if err := server.FlushDue(); err != nil {
			t.Fatal(err)
		}
		if len(push.Payloads()) != want {
			t.Fatalf("expected %d alerts, got %d", want, len(push.Payloads()))
		}
	}
	tick(0)
	now = now.Add(10 * time.Minute)
	tick(1)
	tick(1)
	if err := db.ConfigureWatch("dvc_test", "", true, 30, now); err != nil {
		t.Fatal(err)
	}
	tick(1)
	if _, err := db.InsertSample("dvc_test", alertSample(now), now); err != nil {
		t.Fatal(err)
	}
	tick(2)
	tick(2)
}

func TestWatchDefersQuietAlertsAndSkipsAnOutageThatAlreadyEnded(t *testing.T) {
	db, server, push, now := openDelivery(t)
	initial := now
	server.Now = func() time.Time { return now }
	settings, err := db.Settings()
	if err != nil {
		t.Fatal(err)
	}
	settings.QuietStart, settings.QuietEnd = "12:00", "13:00"
	if err := db.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"late", "returned"} {
		if err := db.CreateEnrollment(id, "", now.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		if err := db.Enroll(id, id, id, id, now); err != nil {
			t.Fatal(err)
		}
		if err := db.ConfigureWatch(id, "", true, 10, now); err != nil {
			t.Fatal(err)
		}
	}
	now = initial.Add(10 * time.Minute)
	if err := server.FlushDue(); err != nil || len(push.Payloads()) != 0 {
		t.Fatalf("aviso durante o silêncio: %v", err)
	}
	now = initial.Add(55 * time.Minute)
	if _, err := db.InsertSample("returned", alertSample(now), now); err != nil {
		t.Fatal(err)
	}
	now = initial.Add(time.Hour)
	if err := server.FlushDue(); err != nil {
		t.Fatal(err)
	}
	payloads := push.Payloads()
	if len(payloads) != 1 || !strings.Contains(string(payloads[0]), "atrasada: late") {
		t.Fatalf("deveria avisar apenas sobre o dispositivo ainda atrasado: %q", payloads)
	}
}

func TestDeviceWatchUsesItsOwnSabiaTemplate(t *testing.T) {
	db, server, handler, capture, _, origin := openSabiaSend(t, 202, `{"status":"queued"}`)
	operator := setupOperator(t, handler)
	res := callJSON(t, handler, "PUT", "/v1/admin/sabia", operator, map[string]any{
		"origin": origin, "recipient": "pessoa@exemplo.com", "send_key": "synthetic-send", "deploy_key": "synthetic-deploy",
	})
	if res.Code != 200 {
		t.Fatal(res.Code)
	}
	capture.mu.Lock()
	capture.code = 200
	capture.body = `{"changes":[{"id":"device-watch-v1","operation":"create","confirmation_required":true}]}`
	capture.mu.Unlock()
	plan := callJSON(t, handler, "POST", "/v1/admin/sabia/plan", operator, nil)
	if plan.Code != 200 || !strings.Contains(plan.Body, "device-watch-v1") {
		t.Fatalf("plano sem template de dispositivo: %d", plan.Code)
	}
	capture.mu.Lock()
	capture.body = `{"applied":1,"unchanged":1}`
	capture.mu.Unlock()
	applied := callJSON(t, handler, "POST", "/v1/admin/sabia/apply", operator, map[string]any{"confirmations": []string{"device-watch-v1"}})
	if applied.Code != 200 || !strings.Contains(applied.Body, `"applied":1`) {
		t.Fatalf("sincronização não concluída: %d", applied.Code)
	}
	hits := capture.snapshot()
	if len(hits) != 2 || hits[1].Path != "/v1/template-deployments/apply" ||
		!strings.Contains(hits[1].Body, `"template_key":"device.watch"`) ||
		!strings.Contains(hits[1].Body, `"confirmations":["device-watch-v1"]`) {
		t.Fatal("manifesto ou confirmação ausentes")
	}
	capture.mu.Lock()
	capture.code = 202
	capture.body = `{"status":"queued"}`
	capture.mu.Unlock()
	now := server.Now()
	if err := db.CreateEnrollment("code", "", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := db.Enroll("code", "device", "Notebook", "device-token", now); err != nil {
		t.Fatal(err)
	}
	if err := db.ConfigureWatch("device", "", true, 5, now); err != nil {
		t.Fatal(err)
	}
	server.Now = func() time.Time { return now.Add(5 * time.Minute) }
	if err := server.FlushDue(); err != nil {
		t.Fatal(err)
	}
	hits = capture.snapshot()
	if len(hits) != 3 || hits[2].Path != "/v1/messages" || hits[2].Auth != "Bearer synthetic-send" {
		t.Fatalf("avisos: %d", len(hits))
	}
	var body struct {
		Template string
		Data     map[string]string
	}
	if err := json.Unmarshal([]byte(hits[2].Body), &body); err != nil {
		t.Fatal(err)
	}
	if body.Template != "device.watch" || body.Data["title"] != "Coleta atrasada" || body.Data["message"] != "Coleta atrasada: Notebook" {
		t.Fatalf("template ou dados incorretos: %+v", body)
	}
	rows, err := db.ListSabiaDeliveries(1)
	if err != nil || len(rows) != 1 || rows[0].Status != "queued" {
		t.Fatalf("alerta não aceito: %+v %v", rows, err)
	}
}
