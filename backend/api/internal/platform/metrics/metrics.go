// Package metrics records service metrics and writes them as CloudWatch
// Embedded Metric Format (EMF) log lines: on ECS the log driver ships them to
// CloudWatch, which turns them into metrics (with percentiles) without an
// agent or an SDK. Values are aggregated in memory and flushed every minute.
//
// Each metric is recorded for the service as a whole and, when a dimension
// is given, per that dimension too (e.g. Latency overall and per Module).
package metrics

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"sort"
	"sync"
	"time"
)

// Namespace is the CloudWatch namespace.
const Namespace = "TravelBuddy"

// maxValues is EMF's limit of values per metric per line.
const maxValues = 100

type key struct {
	name, unit, dimName, dimValue string
}

// Recorder aggregates and flushes metrics. The zero value is disabled.
type Recorder struct {
	mu      sync.Mutex
	enabled bool
	service string
	env     string
	out     io.Writer
	values  map[key][]float64
	now     func() time.Time
}

// Default is the process-wide recorder, disabled until Enable is called.
var Default = &Recorder{}

// Enable turns recording on (the app does this outside local development).
func (r *Recorder) Enable(service, env string, out io.Writer) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if out == nil {
		out = os.Stdout
	}
	r.enabled, r.service, r.env, r.out, r.values, r.now = true, service, env, out, map[key][]float64{}, time.Now
}

// Observe records a value, e.g. a latency in milliseconds. dim is an
// optional name and value pair ("Module", "bookings").
func (r *Recorder) Observe(name, unit string, v float64, dim ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.enabled {
		return
	}
	k := key{name: name, unit: unit}
	if len(dim) == 2 {
		k.dimName, k.dimValue = dim[0], dim[1]
	}
	r.values[k] = append(r.values[k], v)
	if len(r.values[k]) >= 10_000 { // a burst: flush early rather than grow
		r.flushLocked()
	}
}

// Count adds n to a counter.
func (r *Recorder) Count(name string, n float64, dim ...string) {
	r.Observe(name, "Count", n, dim...)
}

// Run flushes every interval until ctx ends, then once more.
func (r *Recorder) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			r.Flush()
			return
		case <-t.C:
			r.Flush()
		}
	}
}

// Flush writes everything recorded so far.
func (r *Recorder) Flush() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.flushLocked()
}

func (r *Recorder) flushLocked() {
	if !r.enabled || len(r.values) == 0 {
		return
	}
	keys := make([]key, 0, len(r.values))
	for k := range r.values {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		return a.name+a.dimName+a.dimValue < b.name+b.dimName+b.dimValue
	})
	ts := r.now().UnixMilli()
	for _, k := range keys {
		vals := r.values[k]
		if k.unit == "Count" { // counters: one summed value is enough
			var sum float64
			for _, v := range vals {
				sum += v
			}
			vals = []float64{sum}
		}
		for i := 0; i < len(vals); i += maxValues {
			r.write(ts, k, vals[i:min(i+maxValues, len(vals))])
		}
	}
	r.values = map[key][]float64{}
}

func (r *Recorder) write(ts int64, k key, vals []float64) {
	dims := [][]string{{"Service", "Environment"}}
	line := map[string]any{"Service": r.service, "Environment": r.env}
	if k.dimName != "" {
		dims = [][]string{{"Service", "Environment", k.dimName}}
		line[k.dimName] = k.dimValue
	}
	line["_aws"] = map[string]any{
		"Timestamp": ts,
		"CloudWatchMetrics": []any{map[string]any{
			"Namespace":  Namespace,
			"Dimensions": dims,
			"Metrics":    []any{map[string]string{"Name": k.name, "Unit": k.unit}},
		}},
	}
	if len(vals) == 1 {
		line[k.name] = vals[0]
	} else {
		line[k.name] = vals
	}
	b, _ := json.Marshal(line)
	_, _ = r.out.Write(append(b, '\n'))
}

// Observe records on the default recorder.
func Observe(name, unit string, v float64, dim ...string) { Default.Observe(name, unit, v, dim...) }

// Count counts on the default recorder.
func Count(name string, n float64, dim ...string) { Default.Count(name, n, dim...) }
