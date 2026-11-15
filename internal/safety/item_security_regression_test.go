package safety

import "testing"

func TestItemWriteUsesDocumentedTypesAndRejectsCommandKeys(t *testing.T) {
	for _, tc := range []struct {
		name   string
		params map[string]any
		allow  bool
	}{
		{"SNMP is type 20", map[string]any{"type": 20}, true},
		{"script is type 21", map[string]any{"type": 21}, false},
		{"browser is type 22", map[string]any{"type": 22}, false},
		{"telemetry query is type 24", map[string]any{"type": 24}, true},
		{"unknown future type", map[string]any{"type": 99}, false},
		{"negative type", map[string]any{"type": -1}, false},
		{"passive remote command", map[string]any{"type": 0, "key_": "system.run[id]"}, false},
		{"active remote command", map[string]any{"type": 7, "key_": "system.run[id,nowait]"}, false},
		{"staged command key", map[string]any{"type": 2, "key_": "system.run[id]"}, false},
		{"agent update must name key", map[string]any{"type": 0, "itemid": "1"}, false},
		{"ordinary agent", map[string]any{"type": 0, "key_": "agent.ping"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ClassifyCall("item.update", tc.params)
			if got.Allowed != tc.allow {
				t.Fatalf("allowed=%v, want %v: %s", got.Allowed, tc.allow, got.Reason)
			}
		})
	}
}
