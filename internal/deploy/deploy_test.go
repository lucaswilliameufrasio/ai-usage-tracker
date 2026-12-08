// Package deploy guarda as verificações dos manifestos de implantação.
package deploy

import (
	"os"
	"strings"
	"testing"
)

func TestVPSPublishesOnlyOnLoopback(t *testing.T) {
	raw, err := os.ReadFile("../../compose.vps.yaml")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, `- "127.0.0.1:${TRACKER_PORT:-8787}:8787"`) || strings.Contains(text, "TRACKER_BIND_IP") {
		t.Fatal("a porta HTTP da VPS deve ficar em 127.0.0.1, sem substituição do endereço")
	}
}

// No Uirapuru o gateway publica a rota; o compose não abre porta no host.
func TestUirapuruManifestPublishesNoHostPort(t *testing.T) {
	raw, err := os.ReadFile("../../compose.uirapuru.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "ports:") {
			t.Fatal("o compose do Uirapuru não deve publicar porta no host")
		}
	}
}
