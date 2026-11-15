package service_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stufently/zabbix-ai-cli-mcp/internal/errs"
	"github.com/stufently/zabbix-ai-cli-mcp/internal/service"
	"github.com/stufently/zabbix-ai-cli-mcp/internal/zbxtest"
)

func TestRemovedZabbix8MethodsFailBeforePlanningOrWriting(t *testing.T) {
	methods := []string{"host.massupdate", "hostgroup.massupdate", "template.massupdate", "templategroup.massupdate", "hostinterface.create", "hostinterface.update", "hostinterface.delete", "hostinterface.massadd", "hostinterface.massremove", "hostinterface.replacehostinterfaces"}
	for _, method := range methods {
		t.Run(method, func(t *testing.T) {
			srv := zbxtest.New(t, "7.4.16")
			svc := newService(t, srv)
			plan, err := svc.PlanRawCall(context.Background(), "prod", method, map[string]any{"hostid": "1"})
			if err != nil {
				t.Fatal(err)
			}
			// A long-lived MCP process must notice an upgrade even with its old
			// version cached, including when applying an already saved plan.
			if _, err := svc.Version(context.Background()); err != nil {
				t.Fatal(err)
			}
			srv.Reply("apiinfo.version", "8.0.0")
			srv.Reply(method, map[string]any{"hostids": []string{"1"}})
			_, err = svc.ApplyPlan(context.Background(), plan)
			var typed *errs.E
			if !errors.As(err, &typed) || typed.Code != errs.CodeUnsupported {
				t.Fatalf("apply after upgrade = %v, want unsupported version", err)
			}
			if len(srv.CallsTo(method)) != 0 {
				t.Fatal("removed method reached the server")
			}
			if _, err := svc.PlanRawCall(context.Background(), "prod", method, map[string]any{"hostid": "1"}); err == nil {
				t.Fatal("a removed method still produced a plan")
			}
		})
	}
}

func TestHistoryFreshnessRespectsThrottleAndKnownIntervals(t *testing.T) {
	for _, tc := range []struct {
		name, delay   string
		preprocessing []any
		age           time.Duration
		stale         bool
	}{
		{"heartbeat still valid", "1m", []any{map[string]any{"type": "20", "params": "1h"}}, 90 * time.Minute, false},
		{"heartbeat expired", "60", []any{map[string]any{"type": "20", "params": "3600"}}, 4 * time.Hour, true},
		{"discard unchanged", "1m", []any{map[string]any{"type": "19", "params": ""}}, 4 * time.Hour, false},
		{"unresolved heartbeat", "1m", []any{map[string]any{"type": "20", "params": "{$HEARTBEAT}"}}, 24 * time.Hour, false},
		{"seconds without suffix", "60", nil, 5 * time.Minute, true},
		{"unresolved interval", "{$INTERVAL}", nil, 24 * time.Hour, false},
		{"custom schedule", "1h;wd1-5h9", nil, 48 * time.Hour, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := zbxtest.New(t, "8.0.0")
			srv.Reply("host.get", []any{zbxtest.Host("10", "web01", nil)})
			srv.Handle("item.get", func(params map[string]any) (any, error) {
				if _, ok := params["selectPreprocessing"]; !ok {
					t.Error("preprocessing not requested from the real API")
				}
				return []any{zbxtest.Item("1", "10", "CPU count", "system.cpu.num", "3", map[string]any{"delay": tc.delay, "preprocessing": tc.preprocessing})}, nil
			})
			srv.Reply("history.get", []any{map[string]any{"itemid": "1", "clock": fmt.Sprint(time.Now().Add(-tc.age).Unix()), "value": "1", "ns": "0"}})
			_, values, _, err := newService(t, srv).LatestValues(context.Background(), service.ItemQuery{Host: "web01"})
			if err != nil {
				t.Fatal(err)
			}
			if len(values) != 1 || values[0].Stale != tc.stale {
				t.Fatalf("values=%+v, want stale=%v", values, tc.stale)
			}
		})
	}
}

func TestBinaryHistoryReadsMetadataWithoutPayload(t *testing.T) {
	for _, empty := range []bool{false, true} {
		t.Run(fmt.Sprint("empty=", empty), func(t *testing.T) {
			srv := zbxtest.New(t, "8.0.0")
			srv.Reply("host.get", []any{zbxtest.Host("10", "web01", nil)})
			srv.Reply("item.get", []any{zbxtest.Item("1", "10", "Screenshot", "screenshot", "5", nil)})
			srv.Handle("history.get", func(params map[string]any) (any, error) {
				fields, ok := params["output"].([]any)
				if !ok {
					t.Error("binary query must explicitly select metadata")
				}
				for _, field := range fields {
					if field == "value" {
						t.Error("binary payload must not be fetched")
					}
				}
				if params["history"] != float64(5) {
					t.Error("wrong binary history selector")
				}
				if empty {
					return []any{}, nil
				}
				return []any{map[string]any{"itemid": "1", "clock": nowClock(), "ns": "0"}}, nil
			})
			svc := newService(t, srv)
			_, values, _, err := svc.LatestValues(context.Background(), service.ItemQuery{Host: "web01"})
			if err != nil {
				t.Fatal(err)
			}
			if len(srv.CallsTo("history.get")) != 1 || values[0].NoData != empty {
				t.Fatalf("binary freshness was invented: %+v", values)
			}
			_, series, err := svc.History(context.Background(), service.HistoryQuery{Host: "web01"})
			if err != nil {
				t.Fatal(err)
			}
			if !empty && (len(series[0].Points) != 1 || series[0].Points[0].Timestamp == "" || !strings.Contains(series[0].Points[0].Value, "binary")) {
				t.Fatalf("missing binary history metadata: %+v", series)
			}
		})
	}
}

func TestZabbix8JSONHistoryKeepsTypeAndText(t *testing.T) {
	srv := zbxtest.New(t, "8.0.0")
	srv.Reply("host.get", []any{zbxtest.Host("10", "web01", nil)})
	srv.Reply("item.get", []any{zbxtest.Item("1", "10", "JSON metric", "json.metric", "6", nil)})
	srv.Handle("history.get", func(params map[string]any) (any, error) {
		if params["history"] != float64(6) {
			t.Error("JSON history selector lost")
		}
		return []any{map[string]any{"itemid": "1", "clock": nowClock(), "value": `{"count":42}`, "ns": "0"}}, nil
	})
	_, values, _, err := newService(t, srv).LatestValues(context.Background(), service.ItemQuery{Host: "web01"})
	if err != nil || len(values) != 1 || values[0].Raw != `{"count":42}` {
		t.Fatalf("JSON value=%+v, error=%v", values, err)
	}
}

func TestNoHistoryDoesNotProveLongHeartbeatIsStale(t *testing.T) {
	srv := zbxtest.New(t, "8.0.0")
	srv.Reply("host.get", []any{zbxtest.Host("10", "web01", nil)})
	srv.Reply("problem.get", []any{})
	srv.Reply("item.get", []any{zbxtest.Item("1", "10", "Stable inventory", "inventory", "4", map[string]any{
		"preprocessing": []any{map[string]any{"type": "20", "params": "30d"}},
	})})
	srv.Reply("history.get", []any{})
	svc := newService(t, srv)
	_, values, _, err := svc.LatestValues(context.Background(), service.ItemQuery{Host: "web01"})
	if err != nil {
		t.Fatal(err)
	}
	if !values[0].NoData || values[0].Stale {
		t.Fatalf("seven-day search cannot prove a 30d heartbeat overdue: %+v", values)
	}
	status, err := svc.StatusOf(context.Background(), "web01")
	if err != nil {
		t.Fatal(err)
	}
	if status.StaleItems != 0 {
		t.Fatalf("status invented %d stale items", status.StaleItems)
	}
}

func TestEventDrivenItemsAreNotConfusedWithPeriodicCounters(t *testing.T) {
	for _, tc := range []struct {
		key   string
		typ   string
		stale bool
	}{
		{`log[/var/log/app.log]`, "7", false},
		{`logrt[/var/log/app.*]`, "7", false},
		{`eventlog[System]`, "7", false},
		{`mqtt.get[,topic]`, "7", false},
		{`log.count[/var/log/app.log]`, "7", true},
		{`logrt.count[/var/log/app.*]`, "7", true},
		{`eventlog.count[System]`, "7", true},
		{`log[custom.script.key]`, "21", true},
	} {
		t.Run(tc.key, func(t *testing.T) {
			srv := zbxtest.New(t, "8.0.0")
			srv.Reply("host.get", []any{zbxtest.Host("10", "web01", nil)})
			srv.Reply("item.get", []any{zbxtest.Item("1", "10", "Log", tc.key, "3", map[string]any{"type": tc.typ, "delay": "1m"})})
			srv.Reply("history.get", []any{map[string]any{"itemid": "1", "clock": fmt.Sprint(time.Now().Add(-time.Hour).Unix()), "value": "0", "ns": "0"}})
			_, values, _, err := newService(t, srv).LatestValues(context.Background(), service.ItemQuery{Host: "web01"})
			if err != nil {
				t.Fatal(err)
			}
			if values[0].Stale != tc.stale {
				t.Fatalf("stale=%v, want %v", values[0].Stale, tc.stale)
			}
		})
	}
}

func TestRemovedMethodVersionRefreshFailsClosed(t *testing.T) {
	srv := zbxtest.New(t, "7.4.16")
	svc := newService(t, srv)
	plan, err := svc.PlanRawCall(context.Background(), "prod", "host.massupdate", map[string]any{"hostid": "1"})
	if err != nil {
		t.Fatal(err)
	}
	srv.Fail("apiinfo.version", -32603, "Internal error", "temporarily unavailable")
	_, err = svc.ApplyPlan(context.Background(), plan)
	var typed *errs.E
	if !errors.As(err, &typed) || typed.Code != errs.CodeAPI || !strings.Contains(typed.Message, "temporarily unavailable") {
		t.Fatalf("wrong failure after version refresh: %v", err)
	}
	if len(srv.CallsTo("host.massupdate")) != 0 {
		t.Fatal("write reached server after failed version refresh")
	}
	_, err = svc.PlanRawCall(context.Background(), "prod", "host.massupdate", map[string]any{"hostid": "1"})
	if !errors.As(err, &typed) || typed.Code != errs.CodeAPI || !strings.Contains(typed.Message, "temporarily unavailable") {
		t.Fatalf("wrong planning failure after version refresh: %v", err)
	}
}

func TestCurrentMethodDoesNotNeedCompatibilityVersionProbe(t *testing.T) {
	srv := zbxtest.New(t, "8.0.0")
	srv.Reply("host.update", map[string]any{"hostids": []string{"1"}})
	svc := newService(t, srv)
	plan, err := svc.PlanRawCall(context.Background(), "prod", "host.update", map[string]any{"hostid": "1", "status": 0})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ApplyPlan(context.Background(), plan); err != nil {
		t.Fatal(err)
	}
	if len(srv.CallsTo("apiinfo.version")) != 0 {
		t.Fatal("ordinary write needlessly probed the version")
	}
	if len(srv.CallsTo("host.update")) != 1 {
		t.Fatal("ordinary write did not execute once")
	}
}
