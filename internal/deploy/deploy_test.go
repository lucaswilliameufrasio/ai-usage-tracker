// Package deploy guarda as verificações dos manifestos de implantação.
package deploy

import (
	"os"
	"strings"
	"testing"
)

// A porta publicada pelo Docker não é fechada pelo firewall do host. O padrão
// precisa ser loopback: um proxy TLS no mesmo host encaminha, e a rede privada
// exige o endereço explícito em TRACKER_BIND_IP.
func TestVPSPublishesOnlyOnLoopbackByDefault(t *testing.T) {
	raw, err := os.ReadFile("../../compose.vps.yaml")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, `${TRACKER_BIND_IP:-127.0.0.1}:${TRACKER_PORT:-8787}:8787`) {
		t.Fatal("a porta da VPS precisa ser publicada em 127.0.0.1 por padrão")
	}
	if strings.Contains(text, `"${TRACKER_PORT:-8787}:8787"`) {
		t.Fatal("porta publicada em todas as interfaces")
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
