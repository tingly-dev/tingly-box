package middleware

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/internal/constant"
	obs2 "github.com/tingly-dev/tingly-box/internal/obs"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// MemoryLog is the HTTP access log for the whole request
// chain. It records one structured entry per request — method, path, status,
// latency, error, and (for AI routes) routing metadata — correlated across
// stages by a request_id. Entries go to the multi-mode logger (text + JSON
// files) and an in-memory ring buffer for the logs API.
//
// It deliberately does NOT capture request/response bodies. Opportunistically
// mirroring bodies here (wrapping c.Request.Body / c.Writer) is unstable —
// it interferes with streaming, Flush/Hijack, and large/Expect-100-continue
// uploads — for little gain: the bodies that matter for diagnosis are recorded
// where they are understood (the handler and the model_request client stage).
type MemoryLog struct {
	logger      *logrus.Logger
	multiLogger *obs2.MultiLogger
}

// NewMemoryLogMiddleware creates the HTTP access log middleware.
func NewMemoryLogMiddleware(multiLogger *obs2.MultiLogger) *MemoryLog {
	if multiLogger == nil {
		// Fallback for test/harness environments where no multi-logger is
		// configured. Follow the process-global logrus level so embedding
		// callers (protocoltest, cli/harness) can silence per-request access
		// logs the same way they silence everything else.
		l := logrus.New()
		l.SetLevel(logrus.StandardLogger().GetLevel())
		if gin.Mode() == gin.TestMode {
			l.SetOutput(io.Discard)
		}
		return &MemoryLog{
			logger:      l,
			multiLogger: nil,
		}
	}
	// Get a logger scoped to HTTP source
	httpLogger := multiLogger.GetLogrusLogger(obs2.LogSourceHTTP)

	return &MemoryLog{
		logger:      httpLogger,
		multiLogger: multiLogger,
	}
}

// Middleware returns a Gin middleware compatible with gin.Logger()
// It logs all HTTP requests to both the multi-mode logger and memory
func (m *MemoryLog) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		path := c.Request.URL.Path
		raw := c.Request.URL.RawQuery

		// Establish a correlation id for this request as early as possible so
		// every stage (routing, protocol conversion, upstream client call)
		// can tie its logs back to one request. Reuse an inbound X-Request-Id
		// when the caller supplies one, otherwise mint a fresh id.
		requestID := c.GetHeader("X-Request-Id")
		if requestID == "" {
			requestID = uuid.NewString()
		}
		// Store on gin context so Gin middleware/handlers that hold *gin.Context
		// can read it via CtxKeyRequestID — e.g. the access log
		// fields below and stage_smart_routing's emitTrace.
		c.Set(constant.CtxKeyRequestID, requestID)
		c.Header("X-Request-Id", requestID)

		// Also carry the id on the Go request context so code that only has
		// context.Context (protocol converters, upstream client calls) can log
		// via logrus.WithContext(ctx). The MultiLogger hook reads it back with
		// RequestIDFromContext and routes those entries to LogSourceModelRequest,
		// stamping them with the id for correlation. This is NOT a body copy —
		// WithContext only swaps the context pointer.
		c.Request = c.Request.WithContext(obs2.ContextWithRequestID(c.Request.Context(), requestID))

		c.Next()

		latency := time.Since(start)
		clientIP := c.ClientIP()
		method := c.Request.Method
		statusCode := c.Writer.Status()
		bodySize := c.Writer.Size()

		if raw != "" {
			path = path + "?" + raw
		}

		// Extract error details if any (including panics caught by gin.Recovery)
		var errorMsg string
		var errorType string
		if len(c.Errors) > 0 {
			// Get the last error (most recent)
			lastErr := c.Errors.Last()
			errorMsg = lastErr.Error()

			// For panic errors, include additional context
			if lastErr.Type == gin.ErrorTypeBind {
				errorType = "bind_error"
			} else if lastErr.Type == gin.ErrorTypePublic {
				errorType = "public_error"
			} else if lastErr.Type == gin.ErrorTypePrivate {
				errorType = "private_error"
			} else {
				// Convert ErrorType to string safely
				errorType = fmt.Sprintf("error_type_%d", lastErr.Type)
			}
		}

		// Build fields with error message if available
		fields := logrus.Fields{
			"type":       "http_request",
			"request_id": requestID,
			"status":     statusCode,
			"latency":    latency,
			"client_ip":  clientIP,
			"method":     method,
			"path":       path,
			"body_size":  bodySize,
			"user_agent": c.Request.UserAgent(),
		}

		// Add error message field if error occurred
		if errorMsg != "" {
			fields["error"] = errorMsg
			errors := make([]map[string]interface{}, 0, len(c.Errors))
			for _, err := range c.Errors {
				errors = append(errors, map[string]interface{}{"message": err.Error(), "type": uint64(err.Type)})
			}
			fields["errors"] = errors
			if recovered := c.GetInt(constant.CtxKeyRecoveredErrorCount); recovered > 0 {
				fields["recovered_errors"] = recovered
			}
			if errorType != "" {
				fields["error_type"] = errorType
			}
		}

		// Append routing metadata when set by AI handlers (absent for non-AI routes)
		if rm := c.GetString(constant.CtxKeyRequestModel); rm != "" {
			fields["request_model"] = rm
		}
		if am := c.GetString(constant.CtxKeyModel); am != "" {
			fields["routed_model"] = am
		}
		if teamID := c.GetString(constant.CtxKeyTeamID); teamID != "" {
			fields["team_id"] = teamID
		}
		if sc := c.GetString(constant.CtxKeyScenario); sc != "" {
			fields["scenario"] = sc
		} else if sc := c.Param("scenario"); sc != "" && strings.HasPrefix(c.Request.URL.Path, "/tingly/") {
			// Auth/validation failures can finish before tracking is set.
			fields["scenario"] = sc
		}
		if pv, exists := c.Get(constant.CtxKeyProvider); exists {
			if p, ok := pv.(*typ.Provider); ok && p != nil {
				fields["routed_provider"] = p.Name
				fields["api_style"] = string(p.APIStyle)
				fields["base_url"] = p.APIBase
			}
		}
		if svcID := c.GetString(constant.CtxKeyLBServiceID); svcID != "" {
			fields["lb_service_id"] = svcID
		}
		if tactic := c.GetString(constant.CtxKeyLBTactic); tactic != "" {
			fields["lb_tactic"] = tactic
		}
		// OTel correlation: present only when tracing is enabled and the
		// request span was sampled — lets the access log jump to the trace.
		if traceID := c.GetString(constant.CtxKeyTraceID); traceID != "" {
			fields["trace_id"] = traceID
		}

		// Log with structured fields including error details
		level := obs2.LevelForStatus(statusCode)
		if errorMsg != "" && statusCode < 400 {
			// Streaming can fail after HTTP 200 has already been committed.
			if len(c.Errors) > c.GetInt(constant.CtxKeyRecoveredErrorCount) {
				level = logrus.ErrorLevel
			} else {
				level = logrus.WarnLevel
			}
		}
		m.logger.WithFields(fields).Log(level, fmt.Sprintf("%s %s %d %v %s %d",
			method,
			path,
			statusCode,
			latency,
			clientIP,
			bodySize,
		))
	}
}

// GetEntries returns all log entries from memory in chronological order
func (m *MemoryLog) GetEntries() []*logrus.Entry {
	if m.multiLogger == nil {
		return []*logrus.Entry{}
	}
	httpLogger := m.multiLogger.WithSource(obs2.LogSourceHTTP)
	return httpLogger.GetMemoryEntries()
}

// GetLatestEntries returns the newest N log entries from memory
func (m *MemoryLog) GetLatestEntries(n int) []*logrus.Entry {
	if m.multiLogger == nil {
		return []*logrus.Entry{}
	}
	httpLogger := m.multiLogger.WithSource(obs2.LogSourceHTTP)
	return httpLogger.GetMemoryLatest(n)
}

// GetEntriesSince returns log entries from memory after the specified time
func (m *MemoryLog) GetEntriesSince(since time.Time) []*logrus.Entry {
	// Get the HTTP scoped memory sink from MultiLogger
	memorySink := m.multiLogger.GetMemorySink(obs2.LogSourceHTTP)
	if memorySink == nil {
		return []*logrus.Entry{}
	}
	return memorySink.GetEntriesSince(since)
}

// GetEntriesByLevel returns log entries from memory matching the specified level
func (m *MemoryLog) GetEntriesByLevel(level logrus.Level) []*logrus.Entry {
	// Get the HTTP scoped memory sink from MultiLogger
	memorySink := m.multiLogger.GetMemorySink(obs2.LogSourceHTTP)
	if memorySink == nil {
		return []*logrus.Entry{}
	}
	return memorySink.GetEntriesByLevel(level)
}

// Clear removes all log entries from memory
func (m *MemoryLog) Clear() {
	if m.multiLogger == nil {
		return
	}
	httpLogger := m.multiLogger.WithSource(obs2.LogSourceHTTP)
	httpLogger.ClearMemory()
}

// Size returns the current number of stored log entries in memory
func (m *MemoryLog) Size() int {
	// Get the HTTP scoped memory sink from MultiLogger and return its size
	memorySink := m.multiLogger.GetMemorySink(obs2.LogSourceHTTP)
	if memorySink == nil {
		return 0
	}
	return memorySink.Size()
}

// Capacity reports the real HTTP log ring capacity for the statistics API.
func (m *MemoryLog) Capacity() int {
	if m.multiLogger == nil {
		return 0
	}
	sink := m.multiLogger.GetMemorySink(obs2.LogSourceHTTP)
	if sink == nil {
		return 0
	}
	return sink.Capacity()
}
