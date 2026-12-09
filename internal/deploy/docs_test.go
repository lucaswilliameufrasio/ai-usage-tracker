package deploy

import (
	"os"
	"strings"
	"testing"
)

// O guia precisa restaurar o conjunto de recuperação inteiro: o snapshot do
// SQLite sozinho não devolve vapid.json nem o cofre, e restaurar em /data/restored
// enquanto o serviço lê /data não recupera a instalação.
func TestDeployGuideRestoresTheRecoverySet(t *testing.T) {
	raw, err := os.ReadFile("../../docs/deploy.md")
	if err != nil {
		t.Fatal(err)
	}
	section := between(t, string(raw), "## Backup, restauração e migração", "## Atualizar")
	for _, want := range []string{
		"vapid.json",
		"vault",
		"TRACKER_VAULT_KEY",
		"compose.recovery.yaml",
		"--dest \"$recovered\"",
		"/caminho/dados-recuperados:/data",
		"/healthz",
	} {
		if !strings.Contains(section, want) {
			t.Fatalf("a recuperação documentada não menciona %q", want)
		}
	}
	for _, avoid := range []string{
		"--dest /data/restored",
		"/data/backup.db",
	} {
		if strings.Contains(section, avoid) {
			t.Fatalf("a recuperação documentada ainda usa %q", avoid)
		}
	}
}

func between(t *testing.T, text string, start string, end string) string {
	t.Helper()
	from := strings.Index(text, start)
	if from < 0 {
		t.Fatalf("seção %q ausente", start)
	}
	rest := text[from:]
	to := strings.Index(rest, end)
	if to < 0 {
		t.Fatalf("seção %q ausente", end)
	}
	return rest[:to]
}
