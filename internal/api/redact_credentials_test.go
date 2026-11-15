package api

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRedactPrefixedCredentialsAndMacroValues(t *testing.T) {
	input := map[string]any{
		"macros":                []any{map[string]any{"macro": "{$DB_PASSWORD}", "value": "synthetic-macro"}, map[string]any{"macro": "{$DB_CONN}", "value": "synthetic-flagged", "type": 1}, map[string]any{"macro": "{$API_TOKEN}", "value": "synthetic-token"}, map[string]any{"macro": "{$SNMP_COMMUNITY}", "value": "synthetic-community"}},
		"variables":             []any{map[string]any{"name": "{$API_TOKEN}", "value": "synthetic-var"}, map[string]any{"name": "{$API_TOKEN:\"prod\"}", "value": "synthetic-context"}},
		"filter":                map[string]any{"macro": "{#FSNAME}", "value": "^/$"},
		"snmpv3_authpassphrase": "synthetic-auth",
		"snmpv3_privpassphrase": "synthetic-private",
		"sp_private_key":        "synthetic-key",
		"headers": []any{
			map[string]any{"name": "Cookie", "value": "synthetic-cookie"},
			map[string]any{"name": "Api-Key", "value": "synthetic-api"},
		},
		"hostid": "1",
	}
	encoded, err := json.Marshal(Redact(input))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "synthetic-") {
		t.Fatal("credential leaked")
	}
	if !strings.Contains(string(encoded), `"value":"^/$"`) {
		t.Fatal("non-secret LLD filter masked")
	}
	if input["snmpv3_authpassphrase"] != "synthetic-auth" {
		t.Fatal("request mutated")
	}
	if !strings.Contains(string(encoded), `"hostid":"1"`) {
		t.Fatal("ordinary field changed")
	}
}
