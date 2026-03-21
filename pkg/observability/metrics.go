package observability

import (
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Metrics collects server-level metrics in a thread-safe, dependency-free way.
// It exposes Prometheus-compatible text format via ServeHTTP.
type Metrics struct {
	counters   sync.Map // map[string]*counterVec
	histograms sync.Map // map[string]*histogramVec
	gauges     sync.Map // map[string]*gaugeVec
}

// NewMetrics creates a new Metrics collector.
func NewMetrics() *Metrics {
	return &Metrics{}
}

// ─── Counter ────────────────────────────────────────────────────────────────

type counterVec struct {
	name   string
	help   string
	values sync.Map // map[string]*atomic.Int64  (labels hash → value)
}

type counterEntry struct {
	labels map[string]string
	value  atomic.Int64
}

// Counter returns a named counter vector. Creates it on first call.
func (m *Metrics) Counter(name, help string) *CounterHandle {
	v, _ := m.counters.LoadOrStore(name, &counterVec{name: name, help: help})
	return &CounterHandle{vec: v.(*counterVec)}
}

// CounterHandle provides increment operations on a counter.
type CounterHandle struct {
	vec *counterVec
}

// Inc increments the counter with the given labels by 1.
func (h *CounterHandle) Inc(labels map[string]string) {
	h.Add(labels, 1)
}

// Add increments the counter with the given labels by n.
func (h *CounterHandle) Add(labels map[string]string, n int64) {
	key := labelsKey(labels)
	v, _ := h.vec.values.LoadOrStore(key, &counterEntry{labels: labels})
	v.(*counterEntry).value.Add(n)
}

// ─── Gauge ──────────────────────────────────────────────────────────────────

type gaugeVec struct {
	name   string
	help   string
	values sync.Map
}

type gaugeEntry struct {
	labels map[string]string
	value  atomic.Int64 // stores float64 bits
}

// Gauge returns a named gauge vector.
func (m *Metrics) Gauge(name, help string) *GaugeHandle {
	v, _ := m.gauges.LoadOrStore(name, &gaugeVec{name: name, help: help})
	return &GaugeHandle{vec: v.(*gaugeVec)}
}

// GaugeHandle provides set/inc/dec operations on a gauge.
type GaugeHandle struct {
	vec *gaugeVec
}

// Set sets the gauge value.
func (h *GaugeHandle) Set(labels map[string]string, val float64) {
	key := labelsKey(labels)
	v, _ := h.vec.values.LoadOrStore(key, &gaugeEntry{labels: labels})
	v.(*gaugeEntry).value.Store(int64(math.Float64bits(val)))
}

// Inc increments the gauge by 1.
func (h *GaugeHandle) Inc(labels map[string]string) {
	h.Add(labels, 1)
}

// Dec decrements the gauge by 1.
func (h *GaugeHandle) Dec(labels map[string]string) {
	h.Add(labels, -1)
}

// Add adds a delta to the gauge.
func (h *GaugeHandle) Add(labels map[string]string, delta float64) {
	key := labelsKey(labels)
	v, _ := h.vec.values.LoadOrStore(key, &gaugeEntry{labels: labels})
	entry := v.(*gaugeEntry)
	for {
		old := entry.value.Load()
		newVal := math.Float64frombits(uint64(old)) + delta
		if entry.value.CompareAndSwap(old, int64(math.Float64bits(newVal))) {
			return
		}
	}
}

// ─── Histogram ──────────────────────────────────────────────────────────────

// DefaultHTTPBuckets are latency buckets in seconds, suitable for HTTP requests.
var DefaultHTTPBuckets = []float64{
	0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10,
}

type histogramVec struct {
	name    string
	help    string
	buckets []float64
	values  sync.Map
}

type histogramEntry struct {
	labels  map[string]string
	buckets []float64
	counts  []atomic.Int64 // one per bucket + 1 for +Inf
	sum     atomic.Int64   // float64 bits
	count   atomic.Int64
}

// Histogram returns a named histogram vector.
func (m *Metrics) Histogram(name, help string, buckets []float64) *HistogramHandle {
	if len(buckets) == 0 {
		buckets = DefaultHTTPBuckets
	}
	v, _ := m.histograms.LoadOrStore(name, &histogramVec{
		name:    name,
		help:    help,
		buckets: buckets,
	})
	return &HistogramHandle{vec: v.(*histogramVec)}
}

// HistogramHandle provides observe operations on a histogram.
type HistogramHandle struct {
	vec *histogramVec
}

// Observe records a value in the histogram.
func (h *HistogramHandle) Observe(labels map[string]string, val float64) {
	key := labelsKey(labels)
	v, _ := h.vec.values.LoadOrStore(key, newHistogramEntry(labels, h.vec.buckets))
	entry := v.(*histogramEntry)

	entry.count.Add(1)
	for {
		old := entry.sum.Load()
		newSum := math.Float64frombits(uint64(old)) + val
		if entry.sum.CompareAndSwap(old, int64(math.Float64bits(newSum))) {
			break
		}
	}
	for i, bound := range entry.buckets {
		if val <= bound {
			entry.counts[i].Add(1)
		}
	}
	// +Inf bucket always gets incremented
	entry.counts[len(entry.buckets)].Add(1)
}

// ObserveDuration is a convenience to observe a duration in seconds.
func (h *HistogramHandle) ObserveDuration(labels map[string]string, d time.Duration) {
	h.Observe(labels, d.Seconds())
}

func newHistogramEntry(labels map[string]string, buckets []float64) *histogramEntry {
	return &histogramEntry{
		labels:  labels,
		buckets: buckets,
		counts:  make([]atomic.Int64, len(buckets)+1), // +1 for +Inf
	}
}

// ─── Prometheus Exposition ──────────────────────────────────────────────────

// Handler returns an http.Handler that serves metrics in Prometheus text format.
func (m *Metrics) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		var b strings.Builder
		m.writeCounters(&b)
		m.writeGauges(&b)
		m.writeHistograms(&b)
		_, _ = w.Write([]byte(b.String()))
	})
}

func (m *Metrics) writeCounters(b *strings.Builder) {
	m.counters.Range(func(_, v any) bool {
		cv := v.(*counterVec)
		fmt.Fprintf(b, "# HELP %s %s\n", cv.name, cv.help)
		fmt.Fprintf(b, "# TYPE %s counter\n", cv.name)
		cv.values.Range(func(_, ev any) bool {
			e := ev.(*counterEntry)
			fmt.Fprintf(b, "%s%s %d\n", cv.name, formatLabels(e.labels), e.value.Load())
			return true
		})
		return true
	})
}

func (m *Metrics) writeGauges(b *strings.Builder) {
	m.gauges.Range(func(_, v any) bool {
		gv := v.(*gaugeVec)
		fmt.Fprintf(b, "# HELP %s %s\n", gv.name, gv.help)
		fmt.Fprintf(b, "# TYPE %s gauge\n", gv.name)
		gv.values.Range(func(_, ev any) bool {
			e := ev.(*gaugeEntry)
			val := math.Float64frombits(uint64(e.value.Load()))
			fmt.Fprintf(b, "%s%s %g\n", gv.name, formatLabels(e.labels), val)
			return true
		})
		return true
	})
}

func (m *Metrics) writeHistograms(b *strings.Builder) {
	m.histograms.Range(func(_, v any) bool {
		hv := v.(*histogramVec)
		fmt.Fprintf(b, "# HELP %s %s\n", hv.name, hv.help)
		fmt.Fprintf(b, "# TYPE %s histogram\n", hv.name)
		hv.values.Range(func(_, ev any) bool {
			e := ev.(*histogramEntry)
			for i, bound := range e.buckets {
				fmt.Fprintf(b, "%s_bucket%s %d\n", hv.name,
					formatLabelsWithLE(e.labels, bound), e.counts[i].Load())
			}
			fmt.Fprintf(b, "%s_bucket%s %d\n", hv.name,
				formatLabelsWithLE(e.labels, math.Inf(1)), e.counts[len(e.buckets)].Load())
			sum := math.Float64frombits(uint64(e.sum.Load()))
			fmt.Fprintf(b, "%s_sum%s %g\n", hv.name, formatLabels(e.labels), sum)
			fmt.Fprintf(b, "%s_count%s %d\n", hv.name, formatLabels(e.labels), e.count.Load())
			return true
		})
		return true
	})
}

// ─── Label Helpers ──────────────────────────────────────────────────────────

func labelsKey(labels map[string]string) string {
	if len(labels) == 0 {
		return ""
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(labels[k])
	}
	return b.String()
}

func formatLabels(labels map[string]string) string {
	if len(labels) == 0 {
		return ""
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "%s=%q", k, labels[k])
	}
	b.WriteByte('}')
	return b.String()
}

func formatLabelsWithLE(labels map[string]string, le float64) string {
	merged := make(map[string]string, len(labels)+1)
	for k, v := range labels {
		merged[k] = v
	}
	if math.IsInf(le, 1) {
		merged["le"] = "+Inf"
	} else {
		merged["le"] = fmt.Sprintf("%g", le)
	}
	return formatLabels(merged)
}
