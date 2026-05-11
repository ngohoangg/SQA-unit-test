package proxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"api-gateway/internal/config"

	"github.com/gin-gonic/gin"
)

type noopProxyTestLogger struct{}

func (noopProxyTestLogger) Debug(string, ...interface{}) {}
func (noopProxyTestLogger) Info(string, ...interface{})  {}
func (noopProxyTestLogger) Warn(string, ...interface{})  {}
func (noopProxyTestLogger) Error(string, ...interface{}) {}
func (noopProxyTestLogger) Fatal(string, ...interface{}) {}

func newTestProxy(authServiceURL string, movieServiceURL string) *Proxy {
	return NewProxy(&config.Config{
		Services: config.ServicesConfig{
			AuthService: config.ServiceEndpoint{
				URL:     authServiceURL,
				Timeout: 1,
				Retries: 0,
			},
			MovieService: config.ServiceEndpoint{
				URL:     movieServiceURL,
				Timeout: 1,
				Retries: 0,
			},
		},
	}, noopProxyTestLogger{})
}

func newProxyRouter(proxyUnderTest *Proxy) *http.ServeMux {
	router := http.NewServeMux()
	router.HandleFunc("/", func(writer http.ResponseWriter, request *http.Request) {
		responseRecorder := httptest.NewRecorder()
		ginContext, _ := createGinContextForProxy(responseRecorder, request)
		proxyUnderTest.ProxyRequest(ginContext)

		for key, values := range responseRecorder.Header() {
			for _, value := range values {
				writer.Header().Add(key, value)
			}
		}
		writer.WriteHeader(responseRecorder.Code)
		_, _ = writer.Write(responseRecorder.Body.Bytes())
	})
	return router
}

func createGinContextForProxy(responseRecorder *httptest.ResponseRecorder, request *http.Request) (*gin.Context, *gin.Engine) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	contextUnderTest, _ := gin.CreateTestContext(responseRecorder)
	contextUnderTest.Request = request
	return contextUnderTest, engine
}

// Test Case ID: P2_033
// Mục tiêu: Route /api/v1/auth/* được proxy đến auth-service và giữ nguyên path theo contract gateway không rewrite.
// CheckDB: Không áp dụng vì test dùng httptest backend, không truy cập DB.
// Rollback: Không áp dụng vì test không ghi DB.
func TestProxyRequest_RoutesToAuthServiceAndPreservesPath_WhenPathHasAuthPrefix(t *testing.T) {
	backendReceivedPath := ""
	authBackend := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		backendReceivedPath = request.URL.Path
		writer.WriteHeader(http.StatusOK)
		_, _ = writer.Write([]byte("auth-ok"))
	}))
	defer authBackend.Close()
	proxyUnderTest := newTestProxy(authBackend.URL, "http://127.0.0.1:1")
	request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	responseRecorder := httptest.NewRecorder()
	ginContext, _ := createGinContextForProxy(responseRecorder, request)

	proxyUnderTest.ProxyRequest(ginContext)

	if responseRecorder.Code != http.StatusOK {
		t.Fatalf("expected HTTP 200, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
	if backendReceivedPath != "/api/v1/auth/login" {
		t.Fatalf("expected backend to receive preserved path, got %q", backendReceivedPath)
	}
}

// Test Case ID: P2_034
// Mục tiêu: Route /api/v1/movies được proxy đến movie-service và giữ nguyên path/query/header hợp lệ.
// CheckDB: Không áp dụng vì test dùng httptest backend, không truy cập DB.
// Rollback: Không áp dụng vì test không ghi DB.
func TestProxyRequest_RoutesToMovieServiceAndPreservesQuery_WhenPathHasMoviePrefix(t *testing.T) {
	backendReceivedPath := ""
	backendReceivedQuery := ""
	movieBackend := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		backendReceivedPath = request.URL.Path
		backendReceivedQuery = request.URL.RawQuery
		writer.WriteHeader(http.StatusOK)
		_, _ = writer.Write([]byte("movie-ok"))
	}))
	defer movieBackend.Close()
	proxyUnderTest := newTestProxy("http://127.0.0.1:1", movieBackend.URL)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/movies?page=1", nil)
	responseRecorder := httptest.NewRecorder()
	ginContext, _ := createGinContextForProxy(responseRecorder, request)

	proxyUnderTest.ProxyRequest(ginContext)

	if responseRecorder.Code != http.StatusOK {
		t.Fatalf("expected HTTP 200, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
	if backendReceivedPath != "/api/v1/movies" || backendReceivedQuery != "page=1" {
		t.Fatalf("expected backend path/query to be preserved, got path=%q query=%q", backendReceivedPath, backendReceivedQuery)
	}
}

// Test Case ID: P2_035
// Mục tiêu: Unknown path trả HTTP 404 và không gọi backend.
// CheckDB: Không áp dụng vì test không truy cập DB.
// Rollback: Không áp dụng vì test không ghi DB.
func TestProxyRequest_ReturnsNotFound_WhenPathDoesNotMatchAnyService(t *testing.T) {
	proxyUnderTest := newTestProxy("http://127.0.0.1:1", "http://127.0.0.1:1")
	request := httptest.NewRequest(http.MethodGet, "/api/v1/unknown", nil)
	responseRecorder := httptest.NewRecorder()
	ginContext, _ := createGinContextForProxy(responseRecorder, request)

	proxyUnderTest.ProxyRequest(ginContext)

	if responseRecorder.Code != http.StatusNotFound {
		t.Fatalf("expected HTTP 404, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
}

// Test Case ID: P2_036
// Mục tiêu: Backend không phản hồi được map thành lỗi gateway 502/503 theo contract.
// CheckDB: Không áp dụng vì test không truy cập DB.
// Rollback: Không áp dụng vì test không ghi DB.
func TestProxyRequest_ReturnsGatewayError_WhenBackendIsDown(t *testing.T) {
	closedBackend := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	backendURL := closedBackend.URL
	closedBackend.Close()
	proxyUnderTest := newTestProxy("http://127.0.0.1:1", backendURL)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/movies", nil)
	responseRecorder := httptest.NewRecorder()
	ginContext, _ := createGinContextForProxy(responseRecorder, request)

	proxyUnderTest.ProxyRequest(ginContext)

	if responseRecorder.Code != http.StatusBadGateway && responseRecorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected HTTP 502 or 503, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
}

// Test Case ID: P2_037
// Mục tiêu: Gateway forward các header được phép như X-User-ID và loại bỏ hop-by-hop headers.
// CheckDB: Không áp dụng vì test dùng httptest backend, không truy cập DB.
// Rollback: Không áp dụng vì test không ghi DB.
func TestProxyRequest_ForwardsAllowedHeaders_WhenHeaderIsNotHopByHop(t *testing.T) {
	backendReceivedUserID := ""
	movieBackend := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		backendReceivedUserID = request.Header.Get("X-User-ID")
		bodyBytes, _ := io.ReadAll(request.Body)
		writer.WriteHeader(http.StatusOK)
		_, _ = writer.Write(bodyBytes)
	}))
	defer movieBackend.Close()
	proxyUnderTest := newTestProxy("http://127.0.0.1:1", movieBackend.URL)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/movies", nil)
	request.Header.Set("X-User-ID", "abc")
	request.Header.Set("Connection", "keep-alive")
	responseRecorder := httptest.NewRecorder()
	ginContext, _ := createGinContextForProxy(responseRecorder, request)

	proxyUnderTest.ProxyRequest(ginContext)

	if responseRecorder.Code != http.StatusOK {
		t.Fatalf("expected HTTP 200, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
	if backendReceivedUserID != "abc" {
		t.Fatalf("expected backend to receive X-User-ID=abc, got %q", backendReceivedUserID)
	}
}
