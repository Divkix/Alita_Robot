package httpserver

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	_ "net/http/pprof" // #nosec G108 -- pprof gated behind ENABLE_PPROF env var
	"strconv"
	"sync"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/eko/gocache/lib/v4/store"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	log "github.com/sirupsen/logrus"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"go.opentelemetry.io/otel/trace"

	"github.com/divkix/Alita_Robot/alita/config"
	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/monitoring"
	"github.com/divkix/Alita_Robot/alita/utils/cache"
	"github.com/divkix/Alita_Robot/alita/utils/error_handling"
	"github.com/divkix/Alita_Robot/alita/utils/metrics"
	"github.com/divkix/Alita_Robot/alita/utils/tracing"
)

// maxRequestBodySize defines the maximum allowed request body size (10MB)
// This prevents DoS attacks where attackers send gigabytes of data to cause OOM
const (
	maxRequestBodySize = 10 * 1024 * 1024

	webhookRoute    = "/webhook"
	webhookSpanName = http.MethodPost + " " + webhookRoute
)

type Server struct {
	mux              *http.ServeMux
	server           *http.Server
	port             int
	bot              *gotgbot.Bot
	dispatcher       *ext.Dispatcher
	secret           string
	metricsAuthToken string
	webhookEnabled   bool
	pprofEnabled     bool
	startTime        time.Time
	dispatchWG       sync.WaitGroup
	dispatchMu       sync.Mutex
	dispatchQueue    chan webhookUpdate
	dispatchStopped  bool
	dispatchContext  context.Context
	dispatchCancel   context.CancelFunc
}

type webhookUpdate struct {
	ctx    context.Context
	update gotgbot.Update
}

func New(port int, startTime time.Time) *Server {
	ctx, cancel := context.WithCancel(context.Background())
	return &Server{
		mux:             http.NewServeMux(),
		port:            port,
		startTime:       startTime,
		dispatchContext: ctx,
		dispatchCancel:  cancel,
	}
}

type HealthStatus struct {
	Status  string          `json:"status"`
	Checks  map[string]bool `json:"checks"`
	Version string          `json:"version"`
	Uptime  string          `json:"uptime"`
}

func checkDatabase() bool {
	if db.DB == nil {
		return false
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	sqlDB, err := db.DB.DB()
	if err != nil {
		return false
	}

	return sqlDB.PingContext(ctx) == nil
}

func checkRedis() bool {
	mgr := cache.GetCacheManager()
	if mgr == nil {
		return false
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	testKey := "health_check_test"
	err := mgr.Set(ctx, testKey, "ok", store.WithExpiration(5*time.Second))
	if err != nil {
		return false
	}

	_, err = mgr.Get(ctx, testKey)
	_ = mgr.Delete(ctx, testKey)

	return err == nil
}

func (s *Server) RegisterHealth() {
	s.mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		dbHealthy := checkDatabase()
		redisHealthy := checkRedis()

		status := HealthStatus{
			Status: "healthy",
			Checks: map[string]bool{
				"database": dbHealthy,
				"redis":    redisHealthy,
			},
			Version: config.AppConfig.BotVersion,
			Uptime:  time.Since(s.startTime).String(),
		}

		if !dbHealthy || !redisHealthy {
			status.Status = "unhealthy"
			w.WriteHeader(http.StatusServiceUnavailable)
		}

		if err := json.NewEncoder(w).Encode(status); err != nil {
			log.Errorf("[HTTPServer] Failed to encode health status: %v", err)
		}
	})

	log.Info("[HTTPServer] Registered /health endpoint")
}

func (s *Server) SetMetricsAuthToken(token string) {
	s.metricsAuthToken = token
}

// requireMetricsAuth is a middleware that enforces bearer-token authentication
// for metrics endpoints using constant-time comparison to prevent timing attacks.
func (s *Server) requireMetricsAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.metricsAuthToken == "" {
			next.ServeHTTP(w, r)
			return
		}
		const prefix = "Bearer "
		authHeader := r.Header.Get("Authorization")
		if len(authHeader) <= len(prefix) || authHeader[:len(prefix)] != prefix {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		provided := authHeader[len(prefix):]
		if subtle.ConstantTimeCompare([]byte(provided), []byte(s.metricsAuthToken)) != 1 {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) RegisterMetrics() {
	if s.metricsAuthToken == "" {
		log.Warn("[HTTPServer] METRICS_AUTH_TOKEN is not set — /metrics is unauthenticated")
	}
	s.mux.Handle("/metrics", s.requireMetricsAuth(promhttp.Handler()))
	log.Info("[HTTPServer] Registered /metrics endpoint")
}

func (s *Server) RegisterDBMetrics() {
	if s.metricsAuthToken == "" {
		log.Warn("[HTTPServer] METRICS_AUTH_TOKEN is not set — /db_metrics is unauthenticated")
	}
	s.mux.Handle("/db_metrics", s.requireMetricsAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		metrics, err := monitoring.GetCurrentMetrics()
		if err != nil {
			log.Errorf("[HTTPServer] db_metrics: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(metrics); err != nil {
			log.Errorf("[HTTPServer] Failed to encode db metrics: %v", err)
		}
	})))
	log.Info("[HTTPServer] Registered /db_metrics endpoint")
}

func (s *Server) RegisterPPROF() {
	s.mux.Handle("/debug/pprof/", s.requireMetricsAuth(http.DefaultServeMux))

	s.pprofEnabled = true
	log.Info("[HTTPServer] Registered /debug/pprof/* endpoints")
}

// RegisterPanel mounts the admin panel handler at /panel and /panel/. It is
// only called when the panel is enabled; without it both paths stay 404.
func (s *Server) RegisterPanel(handler http.Handler) {
	if handler == nil {
		return
	}
	s.mux.Handle("/panel", handler)
	s.mux.Handle("/panel/", handler)
	log.Info("[HTTPServer] Registered /panel Mini App endpoints")
}

func (s *Server) RegisterWebhook(bot *gotgbot.Bot, dispatcher *ext.Dispatcher, secret, domain string) error {
	s.bot = bot
	s.dispatcher = dispatcher
	s.secret = secret
	s.webhookEnabled = true

	webhookPath := webhookRoute
	s.mux.HandleFunc(webhookPath, s.webhookHandler)

	webhookURL := fmt.Sprintf("%s%s", domain, webhookPath)
	log.Infof("[HTTPServer] Setting webhook URL: %s", webhookURL)

	webhookOpts := &gotgbot.SetWebhookOpts{
		AllowedUpdates:     config.AppConfig.AllowedUpdates,
		DropPendingUpdates: config.AppConfig.DropPendingUpdates,
	}

	if secret != "" {
		webhookOpts.SecretToken = secret
	}

	if _, err := bot.SetWebhook(webhookURL, webhookOpts); err != nil {
		return fmt.Errorf("failed to set webhook: %w", err)
	}

	log.Infof("[HTTPServer] Registered webhook endpoint at %s", webhookPath)
	return nil
}

func (s *Server) webhookHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		log.Error("[HTTPServer] Invalid request method: ", r.Method)
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Trace only requests that carry the secret, so an unauthenticated
	// caller can neither open traces nor attach spans to one it names.
	if !s.validateWebhook(r) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	ctx := tracing.GetPropagator().Extract(r.Context(), propagation.HeaderCarrier(r.Header))
	ctx, span := tracing.StartSpan(
		ctx,
		webhookSpanName,
		trace.WithSpanKind(trace.SpanKindServer),
		trace.WithAttributes(
			semconv.HTTPRequestMethodPost,
			semconv.HTTPRoute(webhookRoute),
			semconv.URLPath(webhookRoute),
			semconv.URLScheme(requestScheme(r)),
			tracing.WorkingModeAttribute(),
		))
	// Server spans mark only 5xx as errors; 4xx gets error.type alone.
	status := http.StatusOK
	defer func() {
		if span.IsRecording() {
			span.SetAttributes(semconv.HTTPResponseStatusCode(status))
			if status >= http.StatusBadRequest {
				span.SetAttributes(semconv.ErrorTypeKey.String(strconv.Itoa(status)))
			}
		}
		span.End()
	}()

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBodySize))
	if err != nil {
		log.WithContext(ctx).Error("[HTTPServer] Failed to read request body: ", err)
		status = http.StatusBadRequest
		http.Error(w, "Bad request", status)
		return
	}
	defer func() {
		if closeErr := r.Body.Close(); closeErr != nil {
			log.Errorf("[HTTPServer] Failed to close request body: %v", closeErr)
		}
	}()

	var update gotgbot.Update
	if err := json.Unmarshal(body, &update); err != nil {
		log.WithContext(ctx).Error("[HTTPServer] Failed to parse update: ", err)
		status = http.StatusBadRequest
		http.Error(w, "Bad request", status)
		return
	}

	if !s.enqueueUpdate(webhookUpdate{ctx: context.WithoutCancel(ctx), update: update}) {
		w.Header().Set("Retry-After", "1")
		status = http.StatusServiceUnavailable
		http.Error(w, "Update queue unavailable", status)
		span.SetStatus(codes.Error, "update queue unavailable")
		return
	}

	w.WriteHeader(http.StatusOK)
	if _, err := w.Write([]byte("OK")); err != nil {
		log.Errorf("[HTTPServer] Failed to write response: %v", err)
	}
}

func (s *Server) enqueueUpdate(update webhookUpdate) bool {
	s.dispatchMu.Lock()
	defer s.dispatchMu.Unlock()
	if s.dispatchStopped || s.dispatcher == nil {
		metrics.WebhookStopped.Inc()
		return false
	}
	if s.dispatchQueue == nil {
		workers := s.dispatcher.MaxUsage()
		if workers <= 0 {
			workers = ext.DefaultMaxRoutines
		}
		s.dispatchQueue = make(chan webhookUpdate, workers)
		for range workers {
			s.dispatchWG.Add(1)
			go func() {
				defer s.dispatchWG.Done()
				for update := range s.dispatchQueue {
					metrics.WebhookQueueDepth.Dec()
					if s.dispatchContext.Err() == nil {
						s.processWebhookUpdate(update)
					}
				}
			}()
		}
	}
	// Counted before the send, so a worker's Dec never runs first.
	metrics.WebhookQueueDepth.Inc()
	select {
	case s.dispatchQueue <- update:
		return true
	default:
		metrics.WebhookQueueDepth.Dec()
		metrics.WebhookQueueFull.Inc()
		return false
	}
}

func (s *Server) processWebhookUpdate(update webhookUpdate) {
	defer error_handling.RecoverFromPanic("ProcessUpdate", "HTTPServer")
	ctx, cancel := context.WithTimeout(update.ctx, 30*time.Second)
	defer cancel()
	stop := context.AfterFunc(s.dispatchContext, cancel)
	defer stop()
	ctx, span := tracing.StartSpan(ctx, "dispatcher.processUpdate")
	defer span.End()
	if err := s.dispatcher.ProcessUpdate(s.bot, &update.update, map[string]any{tracing.ContextDataKey: ctx}); err != nil {
		// The processor has recorded the error or panic on the span.
		log.WithContext(ctx).Error("[HTTPServer] Failed to process update: ", err)
	}
}

func (s *Server) validateWebhook(r *http.Request) bool {
	if s.secret == "" {
		log.Error("[HTTPServer] Webhook secret is required but not configured - rejecting request")
		return false
	}

	secretToken := r.Header.Get("X-Telegram-Bot-Api-Secret-Token")
	if subtle.ConstantTimeCompare([]byte(secretToken), []byte(s.secret)) != 1 {
		log.Error("[HTTPServer] Invalid secret token")
		return false
	}

	return true
}

func (s *Server) Start() error {
	s.server = &http.Server{
		Addr:         fmt.Sprintf(":%d", s.port),
		Handler:      s.mux,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	endpoints := []string{"/health", "/metrics"}
	if s.pprofEnabled {
		endpoints = append(endpoints, "/debug/pprof/*")
	}
	if s.webhookEnabled {
		endpoints = append(endpoints, webhookRoute)
	}
	log.Infof("[HTTPServer] Starting unified HTTP server on port %d with endpoints: %v", s.port, endpoints)

	errChan := make(chan error, 1)

	go func() {
		defer error_handling.RecoverFromPanic("HTTPServer", "main")
		if err := s.server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			select {
			case errChan <- err:
			default:
			}
			log.Errorf("[HTTPServer] Server failed: %v", err)
		}
	}()

	startupTimer := time.NewTimer(100 * time.Millisecond)
	defer startupTimer.Stop()
	select {
	case err := <-errChan:
		return fmt.Errorf("failed to start HTTP server: %w", err)
	case <-startupTimer.C:
		return nil
	}
}

// Stop refuses new webhook updates, shuts the HTTP server down and waits for
// the accepted updates to be dispatched, all within a 10 s grace. At the
// grace it cancels the dispatches' context, which skips the queued updates,
// and keeps waiting for the ones in flight: a handler that outlives its
// cancelled context may still write, and the database closes in a later
// shutdown phase. The shutdown manager bounds that wait. A Shutdown error,
// such as a request still open at the grace, is returned after the wait.
func (s *Server) Stop() error {
	log.Info("[HTTPServer] Shutting down server...")
	s.dispatchMu.Lock()
	if !s.dispatchStopped {
		s.dispatchStopped = true
		if s.dispatchQueue != nil {
			close(s.dispatchQueue)
		}
	}
	s.dispatchMu.Unlock()
	defer s.dispatchCancel()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var shutdownErr error
	if s.server == nil {
		log.Warn("[HTTPServer] Server was never started")
	} else if err := s.server.Shutdown(ctx); err != nil {
		shutdownErr = fmt.Errorf("HTTP server shutdown failed: %w", err)
	}

	dispatchesDone := make(chan struct{})
	go func() {
		s.dispatchWG.Wait()
		close(dispatchesDone)
	}()
	select {
	case <-dispatchesDone:
	case <-ctx.Done():
		log.Warn("[HTTPServer] Webhook dispatches outlived the shutdown grace; cancelling them and waiting")
		s.dispatchCancel()
		<-dispatchesDone
	}
	if shutdownErr != nil {
		return shutdownErr
	}

	log.Info("[HTTPServer] Server stopped gracefully")
	return nil
}

// requestScheme is the scheme of the hop that reached this server; a TLS
// proxy in front of it shows up as http.
func requestScheme(r *http.Request) string {
	if r.TLS != nil {
		return "https"
	}
	return "http"
}
