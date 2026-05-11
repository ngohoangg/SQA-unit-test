package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func newCORSRouter(corsConfig *CORSConfig) *gin.Engine {
	gin.SetMode(gin.TestMode)

	router := gin.New()
	router.Use(CORS(corsConfig))
	router.GET("/resource", func(c *gin.Context) {
		c.String(http.StatusOK, "ok")
	})
	router.OPTIONS("/resource", func(c *gin.Context) {
		c.String(http.StatusOK, "should not be reached")
	})

	return router
}

// Test Case ID: P2_012
// Mục tiêu: DefaultCORSConfig trả về đầy đủ origin, method, header, exposed header, credentials và maxAge theo SRS.
// CheckDB: Không áp dụng vì test chỉ kiểm tra cấu hình middleware.
// Rollback: Không áp dụng vì test không ghi DB.
func TestDefaultCORSConfig_ReturnsExpectedDefaults_WhenCalled(t *testing.T) {
	defaultConfig := DefaultCORSConfig()

	if defaultConfig == nil {
		t.Fatal("expected default CORS config, got nil")
	}
	if len(defaultConfig.AllowOrigins) == 0 || defaultConfig.AllowOrigins[0] != "*" {
		t.Fatalf("expected wildcard origin by default, got %v", defaultConfig.AllowOrigins)
	}
	if !containsString(defaultConfig.AllowMethods, http.MethodGet) || !containsString(defaultConfig.AllowMethods, http.MethodOptions) {
		t.Fatalf("expected default methods to include GET and OPTIONS, got %v", defaultConfig.AllowMethods)
	}
	if !containsString(defaultConfig.AllowHeaders, "Authorization") || !containsString(defaultConfig.AllowHeaders, "Content-Type") {
		t.Fatalf("expected default headers to include Authorization and Content-Type, got %v", defaultConfig.AllowHeaders)
	}
	if !containsString(defaultConfig.ExposeHeaders, "X-RateLimit-Remaining") {
		t.Fatalf("expected exposed rate-limit headers, got %v", defaultConfig.ExposeHeaders)
	}
	if !defaultConfig.AllowCredentials {
		t.Fatal("expected credentials to be allowed by default")
	}
	if defaultConfig.MaxAge != 12*time.Hour {
		t.Fatalf("expected maxAge 12h, got %s", defaultConfig.MaxAge)
	}
}

// Test Case ID: P2_013
// Mục tiêu: Origin nằm trong whitelist được set Access-Control-Allow-Origin đúng bằng request origin.
// CheckDB: Không áp dụng vì test chỉ kiểm tra HTTP header.
// Rollback: Không áp dụng vì test không ghi DB.
func TestCORS_AllowsOrigin_WhenOriginIsWhitelisted(t *testing.T) {
	router := newCORSRouter(&CORSConfig{
		AllowOrigins:     []string{"http://localhost:3000"},
		AllowMethods:     []string{http.MethodGet},
		AllowHeaders:     []string{"Authorization"},
		ExposeHeaders:    []string{"X-RateLimit-Remaining"},
		AllowCredentials: true,
		MaxAge:           time.Hour,
	})
	request := httptest.NewRequest(http.MethodGet, "/resource", nil)
	request.Header.Set("Origin", "http://localhost:3000")
	responseRecorder := httptest.NewRecorder()

	router.ServeHTTP(responseRecorder, request)

	if responseRecorder.Code != http.StatusOK {
		t.Fatalf("expected HTTP 200, got %d", responseRecorder.Code)
	}
	if got := responseRecorder.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:3000" {
		t.Fatalf("expected allowed origin header, got %q", got)
	}
	if got := responseRecorder.Header().Get("Access-Control-Allow-Credentials"); got != "true" {
		t.Fatalf("expected credentials header true, got %q", got)
	}
}

// Test Case ID: P2_014
// Mục tiêu: Origin không nằm trong whitelist không được cấp Access-Control-Allow-Origin.
// CheckDB: Không áp dụng vì test chỉ kiểm tra HTTP header.
// Rollback: Không áp dụng vì test không ghi DB.
func TestCORS_DoesNotAllowOrigin_WhenOriginIsBlocked(t *testing.T) {
	router := newCORSRouter(&CORSConfig{
		AllowOrigins: []string{"http://localhost:3000"},
		AllowMethods: []string{http.MethodGet},
	})
	request := httptest.NewRequest(http.MethodGet, "/resource", nil)
	request.Header.Set("Origin", "http://evil.com")
	responseRecorder := httptest.NewRecorder()

	router.ServeHTTP(responseRecorder, request)

	if got := responseRecorder.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("expected blocked origin to receive no allow-origin header, got %q", got)
	}
}

// Test Case ID: P2_015
// Mục tiêu: OPTIONS preflight trả HTTP 204 và các CORS header bắt buộc theo config.
// CheckDB: Không áp dụng vì test chỉ kiểm tra HTTP header.
// Rollback: Không áp dụng vì test không ghi DB.
func TestCORS_ReturnsPreflightHeaders_WhenRequestIsOptions(t *testing.T) {
	router := newCORSRouter(&CORSConfig{
		AllowOrigins: []string{"http://localhost:3000"},
		AllowMethods: []string{http.MethodGet, http.MethodPost, http.MethodOptions},
		AllowHeaders: []string{"Authorization", "Content-Type"},
		MaxAge:       time.Hour,
	})
	request := httptest.NewRequest(http.MethodOptions, "/resource", nil)
	request.Header.Set("Origin", "http://localhost:3000")
	responseRecorder := httptest.NewRecorder()

	router.ServeHTTP(responseRecorder, request)

	if responseRecorder.Code != http.StatusNoContent {
		t.Fatalf("expected HTTP 204 for preflight, got %d", responseRecorder.Code)
	}
	if got := responseRecorder.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:3000" {
		t.Fatalf("expected allow-origin header, got %q", got)
	}
	if got := responseRecorder.Header().Get("Access-Control-Allow-Methods"); !strings.Contains(got, http.MethodOptions) {
		t.Fatalf("expected allow-methods to include OPTIONS, got %q", got)
	}
	if got := responseRecorder.Header().Get("Access-Control-Allow-Headers"); !strings.Contains(got, "Authorization") {
		t.Fatalf("expected allow-headers to include Authorization, got %q", got)
	}
	if got := responseRecorder.Header().Get("Access-Control-Max-Age"); got != "3600" {
		t.Fatalf("expected max-age 3600, got %q", got)
	}
}

// Test Case ID: P2_016
// Mục tiêu: checkOrigin trả về origin khi origin khớp pattern wildcard subdomain được SRS hỗ trợ.
// CheckDB: Không áp dụng vì test chỉ kiểm tra helper xử lý chuỗi.
// Rollback: Không áp dụng vì test không ghi DB.
func TestCheckOrigin_ReturnsOrigin_WhenWildcardSubdomainMatches(t *testing.T) {
	allowedOrigin := checkOrigin("http://app.example.com", []string{"*.example.com"})

	if allowedOrigin != "http://app.example.com" {
		t.Fatalf("expected wildcard subdomain to match origin, got %q", allowedOrigin)
	}
}

// Test Case ID: P2_017
// Mục tiêu: checkOrigin trả chuỗi rỗng khi origin không khớp whitelist.
// CheckDB: Không áp dụng vì test chỉ kiểm tra helper xử lý chuỗi.
// Rollback: Không áp dụng vì test không ghi DB.
func TestCheckOrigin_ReturnsEmptyString_WhenOriginDoesNotMatch(t *testing.T) {
	allowedOrigin := checkOrigin("http://x.com", []string{"http://y.com"})

	if allowedOrigin != "" {
		t.Fatalf("expected no allowed origin, got %q", allowedOrigin)
	}
}

// Test Case ID: P2_018
// Mục tiêu: formatDuration chuyển duration 1 giờ sang số giây dạng chuỗi.
// CheckDB: Không áp dụng vì test chỉ kiểm tra helper xử lý duration.
// Rollback: Không áp dụng vì test không ghi DB.
func TestFormatDuration_ReturnsSeconds_WhenDurationIsOneHour(t *testing.T) {
	formattedDuration := formatDuration(time.Hour)

	if formattedDuration != "3600" {
		t.Fatalf("expected 3600 seconds, got %q", formattedDuration)
	}
}

// Test Case ID: P2_019
// Mục tiêu: SecurityHeaders set các header bảo mật bắt buộc như X-Content-Type-Options, X-Frame-Options và CSP.
// CheckDB: Không áp dụng vì test chỉ kiểm tra HTTP header.
// Rollback: Không áp dụng vì test không ghi DB.
func TestSecurityHeaders_SetsExpectedHeaders_WhenRequestIsHandled(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(SecurityHeaders())
	router.GET("/resource", func(c *gin.Context) {
		c.String(http.StatusOK, "ok")
	})
	request := httptest.NewRequest(http.MethodGet, "/resource", nil)
	responseRecorder := httptest.NewRecorder()

	router.ServeHTTP(responseRecorder, request)

	if got := responseRecorder.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("expected X-Content-Type-Options nosniff, got %q", got)
	}
	if got := responseRecorder.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("expected X-Frame-Options DENY, got %q", got)
	}
	if got := responseRecorder.Header().Get("Content-Security-Policy"); got == "" {
		t.Fatal("expected Content-Security-Policy header to be set")
	}
}

func containsString(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}
