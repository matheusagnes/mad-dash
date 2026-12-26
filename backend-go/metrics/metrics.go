// Package metrics counts what the installation does, for Prometheus to read. No label is
// the name or the id of anything of a customer.
package metrics

import (
	"bytes"
	"context"
	"net/http"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/common/expfmt"

	"app/release"
)

// ContentType is the one of what Write gives.
const ContentType = "text/plain; version=0.0.4; charset=utf-8"

// Most answers that were kept take less than 0.1 s, and a query of a customer rarely takes
// more than the 10 s of the last one.
var buckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

// Metrics counts in the memory of this server, so each server has to be read. A nil one is
// for an installation that does not want them: everything works, and counts nothing.
type Metrics struct {
	registry                           *prometheus.Registry
	requests, renders, queries         *prometheus.CounterVec
	requestTook, renderTook, queryTook *prometheus.HistogramVec
}

func New() *Metrics {
	counter := func(name, help string, labels ...string) *prometheus.CounterVec {
		return prometheus.NewCounterVec(prometheus.CounterOpts{Name: name, Help: help}, labels)
	}
	histogram := func(name, help string, labels ...string) *prometheus.HistogramVec {
		return prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: name, Help: help, Buckets: buckets}, labels)
	}
	m := &Metrics{
		registry:    prometheus.NewRegistry(),
		requests:    counter("mad_dash_http_requests_total", "Requests answered, by family of routes, method and class of status.", "group", "method", "status"),
		requestTook: histogram("mad_dash_http_request_duration_seconds", "How long requests took, by family of routes.", "group"),
		renders:     counter("mad_dash_widget_renders_total", "Widgets drawn, by channel and by whether the answer was kept.", "channel", "cache"),
		renderTook:  histogram("mad_dash_widget_render_duration_seconds", "How long widgets took to draw, from the cache too.", "channel"),
		queries:     counter("mad_dash_query_executions_total", "Queries in the databases of the customers, by engine and result.", "engine", "status"),
		queryTook:   histogram("mad_dash_query_duration_seconds", "How long the databases of the customers took, by engine.", "engine"),
	}
	running := prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "mad_dash_build_info", Help: "Always 1. The labels say what is running."}, []string{"version", "go"})
	golang := ""
	if info, ok := debug.ReadBuildInfo(); ok {
		golang = info.GoVersion
	}
	running.WithLabelValues(release.Version(), golang).Set(1)
	m.registry.MustRegister(m.requests, m.requestTook, m.renders, m.renderTook, m.queries, m.queryTook, running,
		collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))

	return m
}

// Request counts an answer. The route is its name, such as "v1.widgets.render".
func (m *Metrics) Request(route, method string, status int, took time.Duration) {
	if m == nil {
		return
	}
	group := groupOf(route)
	if status == 0 {
		status = http.StatusOK
	}
	if !slices.Contains(methods, method) {
		method = "other" // whoever calls writes what they want there
	}
	m.requests.WithLabelValues(group, method, strconv.Itoa(status/100)+"xx").Inc()
	m.requestTook.WithLabelValues(group).Observe(took.Seconds())
}

var methods = []string{
	http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions,
}

// groupOf keeps drawing apart from the rest of the widgets: a dashboard asks for each of
// its cards, and that is what people wait for.
func groupOf(route string) string {
	channel, rest, _ := strings.Cut(route, ".")
	switch {
	case route == "":
		return "other"
	case route == "v1.widgets.render":
		return "render"
	case channel != "v1":
		return channel
	}
	group, _, _ := strings.Cut(rest, ".")

	return group
}

// Rendered counts a widget that was drawn.
func (m *Metrics) Rendered(channel string, cached bool, took time.Duration) {
	if m == nil {
		return
	}
	cache := "miss"
	if cached {
		cache = "hit"
	}
	m.renders.WithLabelValues(channel, cache).Inc()
	m.renderTook.WithLabelValues(channel).Observe(took.Seconds())
}

// Queried counts a query in the database of a customer.
func (m *Metrics) Queried(engine string, failed bool, took *int64) {
	if m == nil {
		return
	}
	status := "ok"
	if failed {
		status = "error"
	}
	m.queries.WithLabelValues(engine, status).Inc()
	if took != nil {
		m.queryTook.WithLabelValues(engine).Observe((time.Duration(*took) * time.Millisecond).Seconds())
	}
}

// Write gives everything as Prometheus reads it, with what the other processes wrote down
// about the tasks and the queues.
func (m *Metrics) Write(ctx context.Context, tasks, queues []string) ([]byte, error) {
	families, err := prometheus.Gatherers{m.registry, shared(ctx, tasks, queues)}.Gather()
	if err != nil {
		return nil, err
	}
	var text bytes.Buffer
	for _, family := range families {
		if _, err := expfmt.MetricFamilyToText(&text, family); err != nil {
			return nil, err
		}
	}

	return text.Bytes(), nil
}
