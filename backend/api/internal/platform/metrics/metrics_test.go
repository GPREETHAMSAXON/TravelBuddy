package metrics

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestEMF(t *testing.T) {
	var buf bytes.Buffer
	r := &Recorder{}
	r.Observe("Latency", "Milliseconds", 5) // disabled: dropped
	r.Enable("api", "staging", &buf)
	r.now = func() time.Time { return time.UnixMilli(1700000000000) }
	for i := 0; i < 150; i++ {
		r.Observe("Latency", "Milliseconds", float64(i), "Module", "bookings")
	}
	r.Count("ServerErrors", 1)
	r.Count("ServerErrors", 2)
	r.Flush()
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 3 { // 150 latencies in two lines of at most 100, one counter
		t.Fatalf("lines = %d: %s", len(lines), buf.String())
	}
	var l map[string]any
	_ = json.Unmarshal([]byte(lines[0]), &l)
	aws := l["_aws"].(map[string]any)
	cwm := aws["CloudWatchMetrics"].([]any)[0].(map[string]any)
	if aws["Timestamp"].(float64) != 1700000000000 || cwm["Namespace"] != "TravelBuddy" || l["Module"] != "bookings" ||
		len(l["Latency"].([]any)) != 100 || cwm["Dimensions"].([]any)[0].([]any)[2] != "Module" {
		t.Fatalf("line = %s", lines[0])
	}
	_ = json.Unmarshal([]byte(lines[2]), &l)
	if l["ServerErrors"].(float64) != 3 {
		t.Fatalf("counter = %s", lines[2])
	}
	buf.Reset()
	r.Flush()
	if buf.Len() != 0 {
		t.Fatal("flushed twice")
	}
}
