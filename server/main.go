// colordwm analytics collector.
//
// One job: count installs and active installs. It stores append-only JSON lines,
// so there is no database to maintain and nothing to lose if the service dies.
//
//	endpoint  POST /v1/ping   {"id":"<uuid>","e":"launch|heartbeat","v":"1.0.9","o":"26100","a":"x64"}
//	report    GET  /stats?token=<ANALYTICS_TOKEN>   (or Authorization: Bearer <token>)
//	health    GET  /healthz
package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/acme/autocert"
)

const (
	maxBodyBytes     = 4 << 10
	eventsFileName   = "events.jsonl"
	ratePerMinute    = 20
	rateBurst        = 10
	defaultMaxBytes  = 64 << 20 // refuse new events past this, keeps a spammer from filling the disk
	defaultReportTTL = 15 * time.Second
)

var errStoreFull = errors.New("event store is full")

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
	mu       sync.Mutex
	path     string
	file     *os.File
	size     int64
	maxBytes int64
	fullFlag bool
}

func newStore(dir string, maxBytes int64) (*store, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, eventsFileName)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return nil, err
	}
	var size int64
	if info, err := f.Stat(); err == nil {
		size = info.Size()
	}
	return &store{path: path, file: f, size: size, maxBytes: maxBytes}, nil
}

func (s *store) append(ev StoredEvent) error {
	line, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	line = append(line, '\n')

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.maxBytes > 0 && s.size+int64(len(line)) > s.maxBytes {
		if !s.fullFlag {
			s.fullFlag = true
			log.Printf("event store reached %d bytes, refusing new events", s.maxBytes)
		}
		return errStoreFull
	}
	s.fullFlag = false

	n, err := s.file.Write(line)
	s.size += int64(n)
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

func (s *store) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file != nil {
		s.file.Close()
		s.file = nil
	}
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
	mu     sync.Mutex
	perIP  map[string]*bucket
	rate   float64
	burst  float64
	lastGC time.Time
}

func newLimiter(perMinute, burst float64) *limiter {
	return &limiter{
		perIP:  map[string]*bucket{},
		rate:   perMinute / 60.0,
		burst:  burst,
		lastGC: time.Now(),
	}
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
	Date     string `json:"date"`
	Installs int    `json:"installs"`
}

type Report struct {
	TotalInstalls int            `json:"total_installs"`
	NewInstalls24h int           `json:"new_installs_24h"`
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
		if f := firstSeen[id]; now.Sub(f) <= 24*time.Hour {
			r.NewInstalls24h++
		}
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
		} else {
			r.Versions["unknown"]++
		}
		if p := platform[id]; p != "" {
			r.Platforms[p]++
		} else {
			r.Platforms["unknown"]++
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
	trustProxy bool
	reportTTL  time.Duration

	cacheMu    sync.Mutex
	cache      Report
	cacheAt    time.Time
	cacheValid bool
}

func (s *server) handlePing(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !s.limiter.allow(s.clientIP(r)) {
		http.Error(w, "slow down", http.StatusTooManyRequests)
		return
	}

	body := http.MaxBytesReader(w, r.Body, maxBodyBytes)
	defer body.Close()
	raw, err := io.ReadAll(body)
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			http.Error(w, "body too large", http.StatusRequestEntityTooLarge)
			return
		}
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
		if errors.Is(err, errStoreFull) {
			http.Error(w, "storage full", http.StatusServiceUnavailable)
			return
		}
		log.Printf("write failed: %v", err)
		http.Error(w, "storage error", http.StatusInternalServerError)
		return
	}

	s.invalidateReport()
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) handleStats(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		http.NotFound(w, r) // no hint that the route exists
		return
	}
	rep := s.report()
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.Encode(rep)
}

func (s *server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	io.WriteString(w, "ok\n")
}

func (s *server) authorized(r *http.Request) bool {
	if s.statsToken == "" {
		return false
	}
	token := r.URL.Query().Get("token")
	if token == "" {
		const prefix = "Bearer "
		auth := r.Header.Get("Authorization")
		if len(auth) > len(prefix) && strings.EqualFold(auth[:len(prefix)], prefix) {
			token = strings.TrimSpace(auth[len(prefix):])
		}
	}
	if token == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(s.statsToken)) == 1
}

func (s *server) report() Report {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()

	if s.cacheValid && time.Since(s.cacheAt) < s.reportTTL {
		return s.cache
	}
	rep := buildReport(s.store.events())
	s.cache = rep
	s.cacheAt = time.Now()
	s.cacheValid = true
	return rep
}

func (s *server) invalidateReport() {
	s.cacheMu.Lock()
	s.cacheValid = false
	s.cacheMu.Unlock()
}

// ---- daily digest ----

func (s *server) digestText() string {
	r := s.report()
	var b strings.Builder
	b.WriteString("colordwm - " + time.Now().Format("2006-01-02") + "\n")
	fmt.Fprintf(&b, "new installs 24h: %d\n", r.NewInstalls24h)
	fmt.Fprintf(&b, "total installs: %d\n", r.TotalInstalls)
	fmt.Fprintf(&b, "active 24h: %d\n", r.Active24h)
	fmt.Fprintf(&b, "active 7d: %d\n", r.Active7d)
	fmt.Fprintf(&b, "active 30d: %d\n", r.Active30d)
	return b.String()
}

func (s *server) runDigest(webhook, at string) {
	for {
		next, err := nextDigest(time.Now(), at)
		if err != nil {
			log.Printf("digest schedule: %v", err)
			return
		}
		log.Printf("next digest at %s", next.Format("2006-01-02 15:04"))
		time.Sleep(time.Until(next))

		if err := postWebhook(webhook, s.digestText()); err != nil {
			log.Printf("digest failed: %v", err)
		} else {
			log.Print("digest sent")
		}
	}
}

func nextDigest(now time.Time, at string) (time.Time, error) {
	parts := strings.SplitN(at, ":", 2)
	if len(parts) != 2 {
		return time.Time{}, fmt.Errorf("expected HH:MM, got %q", at)
	}
	var hh, mm int
	if _, err := fmt.Sscanf(parts[0], "%d", &hh); err != nil {
		return time.Time{}, err
	}
	if _, err := fmt.Sscanf(parts[1], "%d", &mm); err != nil {
		return time.Time{}, err
	}
	if hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return time.Time{}, fmt.Errorf("time out of range: %q", at)
	}

	next := time.Date(now.Year(), now.Month(), now.Day(), hh, mm, 0, 0, now.Location())
	if !next.After(now) {
		next = next.Add(24 * time.Hour)
	}
	return next, nil
}

func postWebhook(url, content string) error {
	body, err := json.Marshal(map[string]string{"content": content})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "colordwm-analytics")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("webhook answered %d", resp.StatusCode)
	}
	return nil
}

// clientIP returns the address used for rate limiting. X-Forwarded-For is only
// trusted when the service is explicitly deployed behind a proxy; otherwise any
// client could pick a fresh fake IP per request and skate past the limiter.
func (s *server) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}

	// Headers are only trusted when the request arrives over loopback, i.e. from
	// cloudflared or a local reverse proxy. A remote client can never reach this
	// listener directly, so spoofing them is not possible.
	if s.trustProxy && isLoopback(host) {
		if ip := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); ip != "" {
			return ip
		}
		if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
			if i := strings.IndexByte(fwd, ','); i > 0 {
				return strings.TrimSpace(fwd[:i])
			}
			return strings.TrimSpace(fwd)
		}
		if real := r.Header.Get("X-Real-IP"); real != "" {
			return strings.TrimSpace(real)
		}
	}
	return host
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

func main() {
	var (
		dataDir    = flag.String("data", "/var/lib/colordwm-analytics", "directory for events.jsonl and certs")
		listen     = flag.String("listen", "127.0.0.1:8080", "plain HTTP listen address (keep on loopback behind a tunnel)")
		httpAddr   = flag.String("http", ":80", "ACME listen address, used only when -domain is set")
		httpsAddr  = flag.String("https", ":443", "TLS listen address, used only when -domain is set")
		domain     = flag.String("domain", os.Getenv("ACME_DOMAIN"), "public hostname; enables automatic HTTPS when set")
		trustProxy = flag.Bool("trust-proxy", false, "trust CF-Connecting-IP / X-Forwarded-For from loopback")
		behindCF   = flag.Bool("behind-cloudflare", false, "shorthand for -trust-proxy when cloudflared fronts the service")
		maxBytes   = flag.Int64("max-bytes", defaultMaxBytes, "hard cap for events.jsonl, 0 disables")
		reportTTL  = flag.Duration("report-ttl", defaultReportTTL, "how long a computed report is cached")
		reportMode = flag.Bool("report", false, "print the report and exit")
		digestAt   = flag.String("digest-at", "09:00", "local time (HH:MM) for the daily webhook digest")
		digestTest = flag.Bool("digest-test", false, "print the digest message and exit, without sending")
		digestNow  = flag.Bool("digest-now", false, "send the digest right now and exit")
	)
	flag.Parse()

	statsToken := os.Getenv("ANALYTICS_TOKEN")
	if statsToken == "" && !*reportMode {
		log.Print("warning: ANALYTICS_TOKEN is empty, /stats is disabled")
	}

	st, err := newStore(*dataDir, *maxBytes)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer st.close()

	if *reportMode {
		printReport(buildReport(st.events()))
		return
	}

	srv := &server{
		store:      st,
		limiter:    newLimiter(ratePerMinute, rateBurst),
		statsToken: statsToken,
		trustProxy: *trustProxy || *behindCF,
		reportTTL:  *reportTTL,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/ping", srv.handlePing)
	mux.HandleFunc("/stats", srv.handleStats)
	mux.HandleFunc("/healthz", srv.handleHealth)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	handler := securityHeaders(mux)

	if *digestTest {
		fmt.Print(srv.digestText())
		return
	}

	webhook := os.Getenv("DISCORD_WEBHOOK_URL")

	if *digestNow {
		if webhook == "" {
			log.Fatal("DISCORD_WEBHOOK_URL is empty")
		}
		if err := postWebhook(webhook, srv.digestText()); err != nil {
			log.Fatalf("digest: %v", err)
		}
		fmt.Println("digest sent")
		return
	}

	if webhook != "" {
		go srv.runDigest(webhook, *digestAt)
	} else {
		log.Print("DISCORD_WEBHOOK_URL is empty, daily digest disabled")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	localSrv := newHTTPServer(*listen, handler)

	var acmeSrv, tlsSrv *http.Server

	go func() {
		<-ctx.Done()
		log.Print("shutting down")
		shutdown(localSrv)
		if acmeSrv != nil {
			shutdown(acmeSrv)
		}
		if tlsSrv != nil {
			shutdown(tlsSrv)
		}
	}()

	go func() {
		log.Printf("local HTTP on %s", *listen)
		if err := localSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("local listener: %v", err)
		}
	}()

	if *domain == "" {
		<-ctx.Done()
		return
	}

	mgr := &autocert.Manager{
		Prompt:     autocert.AcceptTOS,
		HostPolicy: autocert.HostWhitelist(*domain),
		Cache:      autocert.DirCache(filepath.Join(*dataDir, "certs")),
	}

	acmeSrv = newHTTPServer(*httpAddr, mgr.HTTPHandler(nil))
	tlsSrv = newHTTPServer(*httpsAddr, handler)
	tlsSrv.TLSConfig = mgr.TLSConfig()

	go func() {
		log.Printf("ACME/redirect listener on %s for %s", *httpAddr, *domain)
		if err := acmeSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Printf("acme listener: %v", err)
		}
	}()

	log.Printf("HTTPS listening on %s for %s", *httpsAddr, *domain)
	if err := tlsSrv.ListenAndServeTLS("", ""); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func newHTTPServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
}

func shutdown(h *http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	h.Shutdown(ctx)
}
