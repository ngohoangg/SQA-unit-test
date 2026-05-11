package middleware

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"api-gateway/internal/config"
	"api-gateway/internal/pkg/limiter"

	"github.com/gin-gonic/gin"
)

type scriptedRateLimiter struct {
	allowFunc func(ctx context.Context, key string, limit limiter.Limit) (*limiter.Result, error)
}

func (s scriptedRateLimiter) Allow(ctx context.Context, key string, limit limiter.Limit) (*limiter.Result, error) {
	return s.allowFunc(ctx, key, limit)
}

func newTestRateLimiter(fakeLimiter limiter.Limiter) *RateLimiter {
	return &RateLimiter{
		config: &config.Config{
			RateLimit: config.RateLimitConfig{
				RequestsPerSecond: 10,
				BurstSize:         10,
				WindowSize:        60,
			},
		},
		limiter: fakeLimiter,
		logger:  noopAuthTestLogger{},
		limit: limiter.Limit{
			Rate:   10,
			Burst:  10,
			Period: time.Minute,
		},
	}
}

func newRateLimitedRouter(rateLimiter *RateLimiter) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(rateLimiter.Limit())
	router.GET("/limited", func(c *gin.Context) {
		c.String(http.StatusOK, "ok")
	})
	return router
}

// Test Case ID: P2_020
// Mục tiêu: Request dưới ngưỡng rate limit được gọi next() và có rate-limit header nếu middleware quy định.
// CheckDB: Không áp dụng vì test dùng fake limiter in-memory.
// Rollback: Không áp dụng vì test không ghi DB.
func TestRateLimiter_Limit_CallsNext_WhenRequestIsBelowLimit(t *testing.T) {
	fakeLimiter := scriptedRateLimiter{allowFunc: func(context.Context, string, limiter.Limit) (*limiter.Result, error) {
		return &limiter.Result{Remaining: 5, ResetAfter: time.Minute}, nil
	}}
	rateLimiter := newTestRateLimiter(fakeLimiter)
	router := newRateLimitedRouter(rateLimiter)
	request := httptest.NewRequest(http.MethodGet, "/limited", nil)
	responseRecorder := httptest.NewRecorder()

	router.ServeHTTP(responseRecorder, request)

	if responseRecorder.Code != http.StatusOK {
		t.Fatalf("expected HTTP 200, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
	if got := responseRecorder.Header().Get("X-RateLimit-Remaining"); got != "5" {
		t.Fatalf("expected remaining header 5, got %q", got)
	}
}

// Test Case ID: P2_021
// Mục tiêu: Request thứ 11 trong cùng window bị chặn khi limit là 10 request/window.
// CheckDB: Không áp dụng vì test dùng fake limiter in-memory.
// Rollback: Không áp dụng vì test không ghi DB.
func TestRateLimiter_Limit_ReturnsTooManyRequests_WhenClientReachesLimit(t *testing.T) {
	requestCount := 0
	fakeLimiter := scriptedRateLimiter{allowFunc: func(context.Context, string, limiter.Limit) (*limiter.Result, error) {
		requestCount++
		if requestCount > 10 {
			return &limiter.Result{Remaining: 0, RetryAfter: time.Minute}, limiter.ErrRateLimited
		}
		return &limiter.Result{Remaining: 10 - requestCount, ResetAfter: time.Minute}, nil
	}}
	rateLimiter := newTestRateLimiter(fakeLimiter)
	router := newRateLimitedRouter(rateLimiter)

	for i := 1; i <= 11; i++ {
		request := httptest.NewRequest(http.MethodGet, "/limited", nil)
		responseRecorder := httptest.NewRecorder()
		router.ServeHTTP(responseRecorder, request)

		if i <= 10 && responseRecorder.Code != http.StatusOK {
			t.Fatalf("expected request %d to pass, got HTTP %d", i, responseRecorder.Code)
		}
		if i == 11 && responseRecorder.Code != http.StatusTooManyRequests {
			t.Fatalf("expected request 11 to be rate limited, got HTTP %d", responseRecorder.Code)
		}
	}
}

// Test Case ID: P2_022
// Mục tiêu: Request vượt ngưỡng trả HTTP 429 Too Many Requests và retry metadata.
// CheckDB: Không áp dụng vì test dùng fake limiter in-memory.
// Rollback: Không áp dụng vì test không ghi DB.
func TestRateLimiter_Limit_ReturnsRetryMetadata_WhenClientExceedsLimit(t *testing.T) {
	fakeLimiter := scriptedRateLimiter{allowFunc: func(context.Context, string, limiter.Limit) (*limiter.Result, error) {
		return &limiter.Result{Remaining: 0, RetryAfter: 30 * time.Second}, limiter.ErrRateLimited
	}}
	rateLimiter := newTestRateLimiter(fakeLimiter)
	router := newRateLimitedRouter(rateLimiter)
	request := httptest.NewRequest(http.MethodGet, "/limited", nil)
	responseRecorder := httptest.NewRecorder()

	router.ServeHTTP(responseRecorder, request)

	if responseRecorder.Code != http.StatusTooManyRequests {
		t.Fatalf("expected HTTP 429, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
	if got := responseRecorder.Header().Get("X-RateLimit-Remaining"); got != "0" {
		t.Fatalf("expected remaining header 0, got %q", got)
	}
	if responseRecorder.Header().Get("X-RateLimit-Reset") == "" {
		t.Fatal("expected reset header to be set")
	}
}

// Test Case ID: P2_023
// Mục tiêu: Rate limit tách theo client identity; IP2 không bị block bởi quota của IP1.
// CheckDB: Không áp dụng vì test dùng fake limiter in-memory.
// Rollback: Không áp dụng vì test không ghi DB.
func TestRateLimiter_Limit_SeparatesQuota_WhenClientsHaveDifferentIPAddresses(t *testing.T) {
	requestsByClient := map[string]int{}
	fakeLimiter := scriptedRateLimiter{allowFunc: func(_ context.Context, key string, _ limiter.Limit) (*limiter.Result, error) {
		requestsByClient[key]++
		if requestsByClient[key] > 10 {
			return &limiter.Result{Remaining: 0, RetryAfter: time.Minute}, limiter.ErrRateLimited
		}
		return &limiter.Result{Remaining: 10 - requestsByClient[key], ResetAfter: time.Minute}, nil
	}}
	rateLimiter := newTestRateLimiter(fakeLimiter)
	router := newRateLimitedRouter(rateLimiter)

	for i := 0; i < 10; i++ {
		request := httptest.NewRequest(http.MethodGet, "/limited", nil)
		request.RemoteAddr = net.JoinHostPort("1.2.3.4", strconv.Itoa(10000+i))
		responseRecorder := httptest.NewRecorder()
		router.ServeHTTP(responseRecorder, request)
		if responseRecorder.Code != http.StatusOK {
			t.Fatalf("expected IP1 request %d to pass, got HTTP %d", i+1, responseRecorder.Code)
		}
	}

	requestFromSecondClient := httptest.NewRequest(http.MethodGet, "/limited", nil)
	requestFromSecondClient.RemoteAddr = net.JoinHostPort("5.6.7.8", "20000")
	responseRecorder := httptest.NewRecorder()
	router.ServeHTTP(responseRecorder, requestFromSecondClient)

	if responseRecorder.Code != http.StatusOK {
		t.Fatalf("expected second client to pass independently, got HTTP %d", responseRecorder.Code)
	}
}

// Test Case ID: P2_024
// Mục tiêu: getClientID ưu tiên user identity đã xác thực và trả key dạng user:<id>.
// CheckDB: Không áp dụng vì test chỉ kiểm tra context request.
// Rollback: Không áp dụng vì test không ghi DB.
func TestRateLimiter_GetClientID_ReturnsUserKey_WhenUserIdentityExists(t *testing.T) {
	rateLimiter := newTestRateLimiter(scriptedRateLimiter{})
	gin.SetMode(gin.TestMode)
	contextUnderTest, _ := gin.CreateTestContext(httptest.NewRecorder())
	contextUnderTest.Set("user_id", "abc")

	clientID := rateLimiter.getClientID(contextUnderTest)

	if clientID != "user:abc" {
		t.Fatalf("expected user client id, got %q", clientID)
	}
}

// Test Case ID: P2_025
// Mục tiêu: getClientID dùng IP khi request chưa có user identity.
// CheckDB: Không áp dụng vì test chỉ kiểm tra context request.
// Rollback: Không áp dụng vì test không ghi DB.
func TestRateLimiter_GetClientID_ReturnsIPKey_WhenUserIdentityIsMissing(t *testing.T) {
	rateLimiter := newTestRateLimiter(scriptedRateLimiter{})
	gin.SetMode(gin.TestMode)
	request := httptest.NewRequest(http.MethodGet, "/limited", nil)
	request.RemoteAddr = net.JoinHostPort("1.2.3.4", "12345")
	contextUnderTest, _ := gin.CreateTestContext(httptest.NewRecorder())
	contextUnderTest.Request = request

	clientID := rateLimiter.getClientID(contextUnderTest)

	if clientID != "ip:1.2.3.4" {
		t.Fatalf("expected IP client id, got %q", clientID)
	}
}

// Test Case ID: P2_026
// Mục tiêu: handleRateLimitExceeded trả response HTTP 429 đúng format và remaining=0.
// CheckDB: Không áp dụng vì test chỉ kiểm tra HTTP response.
// Rollback: Không áp dụng vì test không ghi DB.
func TestRateLimiter_HandleRateLimitExceeded_WritesTooManyRequestsResponse(t *testing.T) {
	rateLimiter := newTestRateLimiter(scriptedRateLimiter{})
	gin.SetMode(gin.TestMode)
	responseRecorder := httptest.NewRecorder()
	contextUnderTest, _ := gin.CreateTestContext(responseRecorder)
	contextUnderTest.Request = httptest.NewRequest(http.MethodGet, "/limited", nil)
	contextUnderTest.Request.RemoteAddr = net.JoinHostPort("1.2.3.4", "12345")

	rateLimiter.handleRateLimitExceeded(contextUnderTest, 0, time.Now().Add(time.Minute))

	if responseRecorder.Code != http.StatusTooManyRequests {
		t.Fatalf("expected HTTP 429, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
	if got := responseRecorder.Header().Get("X-RateLimit-Remaining"); got != "0" {
		t.Fatalf("expected remaining header 0, got %q", got)
	}
}
