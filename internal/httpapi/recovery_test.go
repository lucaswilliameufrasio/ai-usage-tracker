package httpapi

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ai-usage-tracker/internal/login"
	"ai-usage-tracker/internal/push"
	"ai-usage-tracker/internal/store"
	"ai-usage-tracker/internal/vault"
)

func TestInstallationRecovery(t *testing.T) {
	db, api, handler, mail, path := openEmail(t, 200, `{"id":"test"}`)
	operator := setupOperator(t, handler)
	saveEmailKey(t, handler, operator, "synthetic-mail")
	saved := callJSON(t, handler, "PUT", "/v1/admin/login-providers/github", operator, map[string]any{"enabled": true, "client_id": "test", "secret": "synthetic-login"})
	if saved.Code != 200 {
		t.Fatal(saved.Code)
	}
	now := api.Now()
	account, err := db.UpsertAccount("github", "42", "", "acct_test", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.CreateEnrollment("code", account.ID, now.AddDate(0, 0, 1)); err != nil {
		t.Fatal(err)
	}
	if err := db.Enroll("code", "device", "test", "hash", now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.InsertSample("device", alertSample(now), now); err != nil {
		t.Fatal(err)
	}
	source := filepath.Dir(path)
	vapid, err := push.LoadOrCreate(filepath.Join(source, "vapid.json"))
	if err != nil {
		t.Fatal(err)
	}
	pushed := make(chan bool, 1)
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pushed <- strings.Contains(r.Header.Get("Authorization"), vapid.PublicKey()) && r.ContentLength > 0
		w.WriteHeader(201)
	}))
	defer endpoint.Close()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding
	if _, err := db.UpsertSubscription(store.PushSubscription{ID: "sub_test", Endpoint: endpoint.URL, P256dh: enc.EncodeToString(key.PublicKey().Bytes()), Auth: enc.EncodeToString(bytes.Repeat([]byte{3}, 16)), CreatedAt: now}); err != nil {
		t.Fatal(err)
	}

	snapshot := filepath.Join(t.TempDir(), "snapshot.db")
	dest := t.TempDir()
	if _, err := db.Snapshot(snapshot); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Restore(snapshot, dest); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(filepath.Join(dest, "vault"), os.DirFS(filepath.Join(source, "vault"))); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(source, "vapid.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "vapid.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	restored, err := store.Open(filepath.Join(dest, "tracker.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	box, err := vault.OpenOwn(filepath.Join(dest, "vault"), bytes.Repeat([]byte{9}, 32))
	if err != nil {
		t.Fatal(err)
	}
	sender, err := push.LoadOrCreate(filepath.Join(dest, "vapid.json"))
	if err != nil {
		t.Fatal(err)
	}
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/token":
			if r.FormValue("client_secret") != "synthetic-login" {
				w.WriteHeader(403)
				return
			}
			io.WriteString(w, `{"access_token":"synthetic","token_type":"bearer"}`)
		case "/user":
			io.WriteString(w, `{"id":42}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer idp.Close()
	recovered := &Server{Store: restored, Vault: box, Sender: sender, Mail: api.Mail, Now: api.Now, Logger: api.Logger,
		Login: &login.Flow{Store: restored, Vault: box, HTTP: idp.Client(), Now: api.Now, Ends: login.Endpoints{GitHubAuthorize: idp.URL + "/authorize", GitHubToken: idp.URL + "/token", GitHubUser: idp.URL + "/user"}}}
	h := recovered.Handler()
	start := trip(t, h, "GET", "/v1/login/github/start", "", nil, nil)
	callback := trip(t, h, "GET", "/v1/login/github/callback?code=test&state="+queryOf(t, start.Location, "state"), "", nil, nil)
	history := trip(t, h, "GET", "/v1/account/samples", "", cookieNamed(callback.Cookies, "tracker_session"), nil)
	if history.Code != 200 || !strings.Contains(history.Body, "smp_aviso") {
		t.Fatal("histórico após login", history.Code)
	}
	if err := recovered.planAlerts(alertSample(now)); err != nil {
		t.Fatal(err)
	}
	if len(mail.requests) != 1 || mail.requests[0].Auth != "Bearer synthetic-mail" {
		t.Fatal("email não recuperado")
	}
	select {
	case ok := <-pushed:
		if !ok {
			t.Fatal("push sem identidade VAPID original")
		}
	default:
		t.Fatal("push não enviado")
	}
}
