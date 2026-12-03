# Avaliação do coletor OpenCode Go

O [contrato OpenAPI do OpenCode V2](https://opencode.ai/docs/openapi.json) distingue duas fontes. `GET /api/experimental/session/stats` mede atividade e tokens de sessões: não há denominador para calcular cota. Já `GET /api/experimental/usage/limits` (`experimental.usage.limits`) retorna medidores de **OpenCode Go** do workspace Console conectado à localização. Não representa toda IA usada pelo OpenCode.

Cada um de `data.go.rolling`, `weekly` e `monthly` tem `percent` entre 0 e 100, `limited` booleano e `resetsAt` em milissegundos Unix. `data` pode ser `null` e `go` é opcional. Isso significa **indisponível**, não uso zero. Os budgets monetários, identificadores, URLs e nomes do workspace não são necessários. A janela móvel não declara a duração: não inventar uma janela de cinco horas.

Exemplo sintético reproduzível, sem abrir sessões ou consultar credenciais:

```sh
jq '.data.go | to_entries | map({janela: .key, percentual: .value.percent, reset_utc: (.value.resetsAt / 1000 | todateiso8601)})' fixtures/opencode-go-limits.json
```

Resultado verificado em 2026-11-30: `rolling` 22%, `weekly` 80%, `monthly` 100%. A fixture passou na validação JSON Schema da resposta HTTP 200 do OpenAPI publicado nessa data. Há uma fonte de cota adequada para um futuro coletor opt-in específico de Go; a rota é experimental e não foi qualificada contra uma conta real. Manter o coletor fora do setup padrão. Estatísticas por token exigiriam outra unidade e outro cartão.
