package service_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stufently/zabbix-ai-cli-mcp/internal/api"
	"github.com/stufently/zabbix-ai-cli-mcp/internal/zbxtest"
)

func TestRawReadsRedactCredentialFieldsAndNamedParameters(t *testing.T) {
	srv := zbxtest.New(t, "8.0.0")
	srv.Reply("mediatype.get", []any{map[string]any{
		"mediatypeid": "1", "name": "Mail", "passwd": "synthetic-smtp-credential",
		"parameters": []any{map[string]any{"name": "botToken", "value": "synthetic-webhook-credential"}},
		"headers":    []any{map[string]any{"name": "Authorization", "value": "synthetic-header-credential"}},
		"details":    map[string]any{"authpassphrase": "synthetic-snmp-auth", "privpassphrase": "synthetic-snmp-private"},
	}})
	result, err := newService(t, srv).RawRead(context.Background(), "mediatype.get", map[string]any{"output": "extend"})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "synthetic-") {
		t.Fatal("raw read leaked a credential")
	}
	if !strings.Contains(string(encoded), api.Redacted) || !strings.Contains(string(encoded), "Mail") {
		t.Fatal("redaction lost the non-secret projection")
	}
}

func TestRawPlanPreviewRedactsButExecutionKeepsCredential(t *testing.T) {
	srv := zbxtest.New(t, "8.0.0")
	srv.Reply("host.update", map[string]any{"hostids": []string{"1"}})
	svc := newService(t, srv)
	params := map[string]any{"hostid": "1", "tls_psk": "synthetic-tls-credential", "macros": []any{map[string]any{"macro": "{$DB_CONN}", "value": "synthetic-flagged", "type": "1"}, map[string]any{"macro": "{$API_TOKEN}", "value": "synthetic-token"}}}
	plan, err := svc.PlanRawCall(context.Background(), "prod", "host.update", params)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := json.Marshal(plan.Changes)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(preview), "synthetic-") || !strings.Contains(string(preview), api.Redacted) {
		t.Fatal("plan preview exposed credential")
	}
	if _, err := svc.ApplyPlan(context.Background(), plan); err != nil {
		t.Fatal(err)
	}
	if params["tls_psk"] != "synthetic-tls-credential" || srv.CallsTo("host.update")[0].Params["tls_psk"] != "synthetic-tls-credential" {
		t.Fatal("redaction changed the actual write")
	}
}
