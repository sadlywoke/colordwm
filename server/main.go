// colordwm analytics collector.
//
// One job: count installs and active installs. It stores append-only JSON lines,
// so there is no database to maintain and nothing to lose if the service dies.
//
//	endpoint  POST /v1/ping   {"id":"<uuid>","e":"launch|heartbeat","v":"1.0.9","o":"26100","a":"x64"}
//	report    GET  /stats?token=<ANALYTICS_TOKEN>
//	health    GET  /healthz
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/acme/autocert"
)

const (
	maxBodyBytes  = 4 << 10
	eventsFile    = "events.jsonl"
	ratePerMinute = 20
)

type incomingEvent struct {
	ID      string `json:"id"`
	Event   string `json:"e"`
	Version string `json:"v"`
	OSBuild string `json:"o"`
	Arch    string `json:"a"`
}

// StoredEvent is what actually lands on disk. The server stamps its own time so
// a client clock cannot rewrite history.
type StoredEvent struct {
	ID      string `json:"id"`
	Event   string `json:"e"`
	Version string `json:"v"`
	OSBuild string `json:"o"`
	Arch    string `json:"a"`
	Time    int64  `json:"t"`
}

type store struct {
	mu   sync.Mutex
	path string
	file *os.File
}

func newStore(dir string) (*store, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, eventsFile)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return nil, err
	}
	return &store{path: path, file: f}, nil
}

func (s *store) append(ev StoredEvent) error {
	line, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	line = append(line, '\n')

	s.mu.Lock()
	defer s.mu.Unlock()
	_, err = s.file.Write(line)
	return err
}

func (s *store) events() []StoredEvent {
	s.mu.Lock()
	defer s.mu.Unlock()

	f, err := os.Open(s.path)
	if err != nil {
		return nil
	}
	defer f.Close()

	var out []StoredEvent
	dec := json.NewDecoder(f)
	for {
		var ev StoredEvent
		if err := dec.Decode(&ev); err != nil {
			break // io.EOF or a torn last line; everything before it still counts
		}
		out = append(out, ev)
	}
	return out
}

// ---- validation ----

func cleanID(id string) (string, bool) {
	if len(id) < 8 || len(id) > 64 {
		return "", false
	}
	for _, r := range id {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f', r >= 'A' && r <= 'F', r == '-':
		default:
			return "", false
		}
	}
	return id, true
}

func cleanText(s string, max int) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
		if b.Len() >= max {
			break
		}
	}
	return b.String()
}

// ---- rate limiting ----

type bucket struct {
	tokens float64
	last   time.Time
}

type limiter struct {
	mu      sync.Mutex
	perIP   map[string]*bucket
	rate    float64
	burst   float64
	lastGC  time.Time
}

func newLimiter(perMinute, burst float64) *limiter {
	return &limiter{perIP: map[string]*bucket{}, rate: perMinute / 60.0, burst: burst, lastGC: time.Now()}
}

func (l *limiter) allow(ip string) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()

	if now.Sub(l.lastGC) > 10*time.Minute {
		for k, b := range l.perIP {
			if now.Sub(b.last) > 10*time.Minute {
				delete(l.perIP, k)
			}
		}
		l.lastGC = now
	}

	b, ok := l.perIP[ip]
	if !ok {
		b = &bucket{tokens: l.burst, last: now}
		l.perIP[ip] = b
	}
	b.tokens += now.Sub(b.last).Seconds() * l.rate
	if b.tokens > l.burst {
		b.tokens = l.burst
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// ---- report ----

type DayCount struct {
	Date    string `json:"date"`
	Installs int   `json:"installs"`
}

type Report struct {
	TotalInstalls int            `json:"total_installs"`
	Active24h     int            `json:"active_24h"`
	Active7d      int            `json:"active_7d"`
	Active30d     int            `json:"active_30d"`
	Launches24h   int            `json:"launches_24h"`
	EventsTotal   int            `json:"events_total"`
	Versions      map[string]int `json:"installs_by_version"`
	Platforms     map[string]int `json:"installs_by_platform"`
	FirstSeen     string         `json:"first_seen,omitempty"`
	LastSeen      string         `json:"last_seen,omitempty"`
	Daily         []DayCount     `json:"daily_active_last_30d"`
}

func buildReport(events []StoredEvent) Report {
	now := time.Now().UTC()
	r := Report{Versions: map[string]int{}, Platforms: map[string]int{}}
	if len(events) == 0 {
		r.Daily = []DayCount{}
		return r
	}

	lastSeen := map[string]time.Time{}
	firstSeen := map[string]time.Time{}
	version := map[string]string{}
	platform := map[string]string{}
	launch24 := map[string]bool{}
	daily := map[string]map[string]bool{}

	var minT, maxT time.Time

	for _, ev := range events {
		at := time.Unix(ev.Time, 0).UTC()
		if minT.IsZero() || at.Before(minT) {
			minT = at
		}
		if maxT.IsZero() || at.After(maxT) {
			maxT = at
		}
		if f, ok := firstSeen[ev.ID]; !ok || at.Before(f) {
			firstSeen[ev.ID] = at
		}
		if l, ok := lastSeen[ev.ID]; !ok || at.After(l) {
			lastSeen[ev.ID] = at
		}
		if ev.Version != "" {
			version[ev.ID] = ev.Version
		}
		if ev.Arch != "" || ev.OSBuild != "" {
			platform[ev.ID] = ev.Arch + "/" + ev.OSBuild
		}
		if ev.Event == "launch" && now.Sub(at) <= 24*time.Hour {
			launch24[ev.ID] = true
		}
		day := at.Format("2006-01-02")
		if daily[day] == nil {
			daily[day] = map[string]bool{}
		}
		daily[day][ev.ID] = true
	}

	r.TotalInstalls = len(lastSeen)
	r.EventsTotal = len(events)
	r.Launches24h = len(launch24)
	for id, t := range lastSeen {
		age := now.Sub(t)
		switch {
		case age <= 24*time.Hour:
			r.Active24h++
			r.Active7d++
			r.Active30d++
		case age <= 7*24*time.Hour:
			r.Active7d++
			r.Active30d++
		case age <= 30*24*time.Hour:
			r.Active30d++
		}
		if v := version[id]; v != "" {
			r.Versions[v]++
		}
		if p := platform[id]; p != "" {
			r.Platforms[p]++
		}
	}

	r.FirstSeen = minT.Format(time.RFC3339)
	r.LastSeen = maxT.Format(time.RFC3339)

	days := make([]string, 0, len(daily))
	for d := range daily {
		days = append(days, d)
	}
	sort.Strings(days)
	if len(days) > 30 {
		days = days[len(days)-30:]
	}
	for _, d := range days {
		r.Daily = append(r.Daily, DayCount{Date: d, Installs: len(daily[d])})
	}
	if r.Daily == nil {
		r.Daily = []DayCount{}
	}
	return r
}

func printReport(r Report) {
	fmt.Printf("total installs : %d\n", r.TotalInstalls)
	fmt.Printf("active 24h     : %d\n", r.Active24h)
	fmt.Printf("active 7d      : %d\n", r.Active7d)
	fmt.Printf("active 30d     : %d\n", r.Active30d)
	fmt.Printf("launches 24h   : %d\n", r.Launches24h)
	fmt.Printf("events total   : %d\n", r.EventsTotal)
	if r.FirstSeen != "" {
		fmt.Printf("first seen     : %s\n", r.FirstSeen)
		fmt.Printf("last seen      : %s\n", r.LastSeen)
	}
	if len(r.Versions) > 0 {
		fmt.Println("versions:")
		keys := make([]string, 0, len(r.Versions))
		for k := range r.Versions {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Printf("  %-12s %d\n", k, r.Versions[k])
		}
	}
	if len(r.Daily) > 0 {
		fmt.Println("daily active (last 30d):")
		for _, d := range r.Daily {
			fmt.Printf("  %s  %d\n", d.Date, d.Installs)
		}
	}
}

// ---- handlers ----

type server struct {
	store      *store
	limiter    *limiter
	statsToken string
}

func (s *server) handlePing(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !s.limiter.allow(clientIP(r)) {
		http.Error(w, "slow down", http.StatusTooManyRequests)
		return
	}

	body := http.MaxBytesReader(w, r.Body, maxBodyBytes)
	defer body.Close()
	raw, err := io.ReadAll(body)
	if err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}

	var in incomingEvent
	if err := json.Unmarshal(raw, &in); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}

	id, ok := cleanID(in.ID)
	if !ok {
		http.Error(w, "bad id", http.StatusBadRequest)
		return
	}
	event := in.Event
	if event != "launch" && event != "heartbeat" {
		event = "launch"
	}

	ev := StoredEvent{
		ID:      id,
		Event:   event,
		Version: cleanText(in.Version, 32),
		OSBuild: cleanText(in.OSBuild, 32),
		Arch:    cleanText(in.Arch, 16),
		Time:    time.Now().Unix(),
	}
	if err := s.store.append(ev); err != nil {
		log.Printf("write failed: %v", err)
		http.Error(w, "storage error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) handleStats(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if s.statsToken == "" || token != s.statsToken {
		http.NotFound(w, r) // no hint that the route exists
		return
	}
	rep := buildReport(s.store.events())
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.Encode(rep)
}

func (s *server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	io.WriteString(w, "ok\n")
}

func clientIP(r *http.Request) string {
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
		if i := strings.IndexByte(fwd, ','); i > 0 {
			return strings.TrimSpace(fwd[:i])
		}
		return strings.TrimSpace(fwd)
	}
	host := r.RemoteAddr
	if i := strings.LastIndexByte(host, ':'); i > 0 {
		host = host[:i]
	}
	return host
}

func main() {
	var (
		dataDir    = flag.String("data", "/var/lib/colordwm-analytics", "directory for events.jsonl and certs")
		httpAddr   = flag.String("http", ":80", "plain HTTP listen address (ACME + redirect)")
		httpsAddr  = flag.String("https", ":443", "TLS listen address")
		domain     = flag.String("domain", os.Getenv("ACME_DOMAIN"), "public hostname; enables automatic HTTPS when set")
		reportMode = flag.Bool("report", false, "print the report and exit")
	)
	flag.Parse()

	statsToken := os.Getenv("ANALYTICS_TOKEN")

	st, err := newStore(*dataDir)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}

	if *reportMode {
		printReport(buildReport(st.events()))
		return
	}

	srv := &server{
		store:      st,
		limiter:    newLimiter(ratePerMinute, 10),
		statsToken: statsToken,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/ping", srv.handlePing)
	mux.HandleFunc("/stats", srv.handleStats)
	mux.HandleFunc("/healthz", srv.handleHealth)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})

	if *domain == "" {
		log.Printf("no -domain set: serving plain HTTP on %s", *httpAddr)
		h := &http.Server{Addr: *httpAddr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
		log.Fatal(h.ListenAndServe())
	}

	mgr := &autocert.Manager{
		Prompt:     autocert.AcceptTOS,
		HostPolicy: autocert.HostWhitelist(*domain),
		Cache:      autocert.DirCache(filepath.Join(*dataDir, "certs")),
	}

	go func() {
		h := &http.Server{
			Addr:              *httpAddr,
			Handler:           mgr.HTTPHandler(nil),
			ReadHeaderTimeout: 10 * time.Second,
		}
		log.Printf("ACME/redirect listener on %s for %s", *httpAddr, *domain)
		log.Fatal(h.ListenAndServe())
	}()

	tlsSrv := &http.Server{
		Addr:              *httpsAddr,
		Handler:           mux,
		TLSConfig:         mgr.TLSConfig(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("HTTPS listening on %s for %s", *httpsAddr, *domain)
	log.Fatal(tlsSrv.ListenAndServeTLS("", ""))
}
