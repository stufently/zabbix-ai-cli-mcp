package api

import (
	"encoding/json"
	"strings"
)

// Redacted replaces the value of every sensitive field.
const Redacted = "[REDACTED]"

var sensitiveKeys = map[string]bool{
	"password":         true,
	"passwd":           true,
	"token":            true,
	"auth":             true,
	"sessionid":        true,
	"current_pas":      true,
	"secret":           true,
	"private_key":      true,
	"ssh_key":          true,
	"tls_psk":          true,
	"tls_psk_identity": true,
	// SNMP community strings are shared credentials that Zabbix keeps in
	// ordinary configuration fields, and a secret macro's value arrives under
	// the same plain name as any other.
	"community":           true,
	"snmp_community":      true,
	"http_password":       true,
	"webhook_secret":      true,
	"client_secret":       true,
	"bind_password":       true,
	"api_token":           true,
	"authorization":       true,
	"cookie":              true,
	"set_cookie":          true,
	"proxy_authorization": true,
	"api_key":             true,
	"apikey":              true,
	"x_api_key":           true,
	"authpassphrase":      true,
	"privpassphrase":      true,
}

// redactBody prepares a request body for debug logging. Values of sensitive
// keys are replaced at any depth. Anything that fails to parse is reported as
// an opaque marker rather than logged verbatim, so a malformed body can never
// leak a credential.
func redactBody(body []byte) string {
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return "[unparsable body omitted]"
	}
	redactValue(v)
	out, err := json.Marshal(v)
	if err != nil {
		return "[unserialisable body omitted]"
	}
	const max = 2000
	s := string(out)
	if len(s) > max {
		return s[:max] + "...[truncated]"
	}
	return s
}

func redactValue(v any) {
	switch t := v.(type) {
	case map[string]any:
		// Macro names need not reveal that their values hold credentials.
		// Keep the same conservative policy as the macro-read prohibition.
		if macro, ok := t["macro"].(string); ok && strings.HasPrefix(macro, "{$") {
			if _, exists := t["value"]; exists {
				t["value"] = Redacted
			}
		}
		for _, field := range []string{"name"} {
			if name, ok := t[field].(string); ok && isSensitive(name) {
				if _, exists := t["value"]; exists {
					t["value"] = Redacted
				}
			}
		}
		for k, child := range t {
			if isSensitive(k) {
				t[k] = Redacted
				continue
			}
			redactValue(child)
		}
	case []any:
		for _, child := range t {
			redactValue(child)
		}
	}
}

func isSensitive(key string) bool {
	k := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(key)), "-", "_")
	if strings.HasPrefix(k, "{") && strings.HasSuffix(k, "}") {
		k = strings.TrimPrefix(strings.TrimSuffix(k, "}"), "{")
		k = strings.TrimPrefix(k, "$")
		k, _, _ = strings.Cut(k, ":")
	}
	if sensitiveKeys[k] {
		return true
	}
	return strings.Contains(k, "password") || strings.Contains(k, "secret") ||
		strings.Contains(k, "passphrase") || strings.Contains(k, "private_key") ||
		strings.Contains(k, "api_key") || strings.Contains(k, "psk") ||
		strings.HasSuffix(k, "token")
}

// Redact returns a deep copy of v with the value of every sensitive field
// replaced, including credential-bearing name/value parameters. It protects
// audit logs and user-facing raw API results without changing actual requests.
func Redact(v any) any {
	data, err := json.Marshal(v)
	if err != nil {
		return Redacted
	}
	var copied any
	if err := json.Unmarshal(data, &copied); err != nil {
		return Redacted
	}
	redactValue(copied)
	return copied
}
