package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"api-gateway/internal/config"
	"api-gateway/internal/pkg/auth"

	"github.com/gin-gonic/gin"
)

type noopAuthTestLogger struct{}

func (noopAuthTestLogger) Debug(string, ...interface{}) {}
func (noopAuthTestLogger) Info(string, ...interface{})  {}
func (noopAuthTestLogger) Warn(string, ...interface{})  {}
func (noopAuthTestLogger) Error(string, ...interface{}) {}
func (noopAuthTestLogger) Fatal(string, ...interface{}) {}

func newTestAuthMiddleware() (*AuthMiddleware, *auth.JWTManager) {
	jwtManager := auth.NewJWTManager("p2-auth-middleware-secret", 24)
	authConfig := &config.Config{
		Auth: config.AuthConfig{
			PublicPaths: []string{
				"/api/v1/auth/*",
				"/api/v1/movies",
			},
			AdminPaths: []string{
				"/api/v1/users/admin/*",
			},
		},
	}

	return NewAuthMiddleware(jwtManager, authConfig, noopAuthTestLogger{}), jwtManager
}

func performAuthenticatedRequest(router *gin.Engine, path string, authorizationHeader string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, path, nil)
	if authorizationHeader != "" {
		request.Header.Set("Authorization", authorizationHeader)
	}
	responseRecorder := httptest.NewRecorder()

	router.ServeHTTP(responseRecorder, request)

	return responseRecorder
}

func newAuthProtectedRouter(authMiddleware *AuthMiddleware, path string, handler gin.HandlerFunc) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(authMiddleware.Authenticate())
	router.GET(path, handler)
	router.POST(path, handler)
	return router
}

// Test Case ID: P2_001
// Mục tiêu: Token hợp lệ được xác thực, request đi tiếp và context có thông tin định danh user/claims theo contract.
// CheckDB: Không áp dụng vì middleware chỉ đọc JWT và ghi context request.
// Rollback: Không áp dụng vì test không ghi DB.
func TestAuthMiddleware_Authenticate_CallsNextAndSetsIdentityContext_WhenTokenIsValid(t *testing.T) {
	authMiddleware, jwtManager := newTestAuthMiddleware()
	validToken, err := jwtManager.GenerateToken("user-001", "user001@cinema.test", "customer")
	if err != nil {
		t.Fatalf("failed to generate test token: %v", err)
	}
	router := newAuthProtectedRouter(authMiddleware, "/api/v1/bookings/me", func(c *gin.Context) {
		userID, hasUserID := c.Get("user_id")
		claims, hasClaims := c.Get("claims")

		c.JSON(http.StatusOK, gin.H{
			"has_user_id": hasUserID,
			"user_id":     userID,
			"has_claims":  hasClaims,
			"claims":      claims != nil,
		})
	})

	responseRecorder := performAuthenticatedRequest(router, "/api/v1/bookings/me", "Bearer "+validToken)

	if responseRecorder.Code != http.StatusOK {
		t.Fatalf("expected authenticated request to pass, got HTTP %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}

	var responseBody map[string]interface{}
	if err := json.Unmarshal(responseRecorder.Body.Bytes(), &responseBody); err != nil {
		t.Fatalf("failed to decode response body: %v", err)
	}
	if responseBody["has_user_id"] != true || responseBody["has_claims"] != true {
		t.Fatalf("expected identity context to be set, got response %+v", responseBody)
	}
}

// Test Case ID: P2_002
// Mục tiêu: Request thiếu Authorization header bị từ chối với HTTP 401.
// CheckDB: Không áp dụng vì middleware không truy cập DB.
// Rollback: Không áp dụng vì test không ghi DB.
func TestAuthMiddleware_Authenticate_ReturnsUnauthorized_WhenTokenIsMissing(t *testing.T) {
	authMiddleware, _ := newTestAuthMiddleware()
	router := newAuthProtectedRouter(authMiddleware, "/api/v1/bookings/me", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	responseRecorder := performAuthenticatedRequest(router, "/api/v1/bookings/me", "")

	if responseRecorder.Code != http.StatusUnauthorized {
		t.Fatalf("expected HTTP 401, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
	if !strings.Contains(responseRecorder.Body.String(), "UNAUTHORIZED") {
		t.Fatalf("expected unauthorized error code in response, got %s", responseRecorder.Body.String())
	}
}

// Test Case ID: P2_003
// Mục tiêu: Authorization header sai định dạng Bearer token bị từ chối với HTTP 401.
// CheckDB: Không áp dụng vì middleware không truy cập DB.
// Rollback: Không áp dụng vì test không ghi DB.
func TestAuthMiddleware_Authenticate_ReturnsUnauthorized_WhenAuthorizationFormatIsInvalid(t *testing.T) {
	authMiddleware, _ := newTestAuthMiddleware()
	router := newAuthProtectedRouter(authMiddleware, "/api/v1/bookings/me", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	responseRecorder := performAuthenticatedRequest(router, "/api/v1/bookings/me", "invalid")

	if responseRecorder.Code != http.StatusUnauthorized {
		t.Fatalf("expected HTTP 401, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
}

// Test Case ID: P2_004
// Mục tiêu: Token hết hạn bị từ chối với HTTP 401 và không cho request đi tiếp.
// CheckDB: Không áp dụng vì middleware không truy cập DB.
// Rollback: Không áp dụng vì test không ghi DB.
func TestAuthMiddleware_Authenticate_ReturnsUnauthorized_WhenTokenExpired(t *testing.T) {
	authMiddleware, _ := newTestAuthMiddleware()
	expiredTokenManager := auth.NewJWTManager("p2-auth-middleware-secret", -1)
	expiredToken, err := expiredTokenManager.GenerateToken("user-001", "user001@cinema.test", "customer")
	if err != nil {
		t.Fatalf("failed to generate expired token: %v", err)
	}
	router := newAuthProtectedRouter(authMiddleware, "/api/v1/bookings/me", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	responseRecorder := performAuthenticatedRequest(router, "/api/v1/bookings/me", "Bearer "+expiredToken)

	if responseRecorder.Code != http.StatusUnauthorized {
		t.Fatalf("expected HTTP 401, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
}

// Test Case ID: P2_005
// Mục tiêu: Public path được cho qua không cần Authorization và không validate JWT.
// CheckDB: Không áp dụng vì middleware không truy cập DB.
// Rollback: Không áp dụng vì test không ghi DB.
func TestAuthMiddleware_Authenticate_SkipsAuth_WhenPathIsPublic(t *testing.T) {
	authMiddleware, _ := newTestAuthMiddleware()
	router := newAuthProtectedRouter(authMiddleware, "/api/v1/movies", func(c *gin.Context) {
		c.String(http.StatusOK, "public")
	})

	responseRecorder := performAuthenticatedRequest(router, "/api/v1/movies", "")

	if responseRecorder.Code != http.StatusOK {
		t.Fatalf("expected public request to pass, got HTTP %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
}

// Test Case ID: P2_006
// Mục tiêu: isPublicPath trả true cho route public login.
// CheckDB: Không áp dụng vì test chỉ kiểm tra route matching in-memory.
// Rollback: Không áp dụng vì test không ghi DB.
func TestAuthMiddleware_IsPublicPath_ReturnsTrue_WhenPathIsPublic(t *testing.T) {
	authMiddleware, _ := newTestAuthMiddleware()

	if !authMiddleware.isPublicPath("/api/v1/auth/login") {
		t.Fatal("expected auth login path to be public")
	}
}

// Test Case ID: P2_007
// Mục tiêu: isPublicPath trả false cho route cần xác thực.
// CheckDB: Không áp dụng vì test chỉ kiểm tra route matching in-memory.
// Rollback: Không áp dụng vì test không ghi DB.
func TestAuthMiddleware_IsPublicPath_ReturnsFalse_WhenPathRequiresAuthentication(t *testing.T) {
	authMiddleware, _ := newTestAuthMiddleware()

	if authMiddleware.isPublicPath("/api/v1/bookings/me") {
		t.Fatal("expected booking path to require authentication")
	}
}

// Test Case ID: P2_008
// Mục tiêu: isAdminPath trả true cho route thuộc nhóm admin được cấu hình trong SRS.
// CheckDB: Không áp dụng vì test chỉ kiểm tra route matching in-memory.
// Rollback: Không áp dụng vì test không ghi DB.
func TestAuthMiddleware_IsAdminPath_ReturnsTrue_WhenPathIsAdminRoute(t *testing.T) {
	authMiddleware, _ := newTestAuthMiddleware()

	if !authMiddleware.isAdminPath("/api/v1/users/admin/users") {
		t.Fatal("expected configured admin users path to be an admin path")
	}
}

// Test Case ID: P2_009
// Mục tiêu: isAdminPath trả false cho route public/catalog không thuộc nhóm admin.
// CheckDB: Không áp dụng vì test chỉ kiểm tra route matching in-memory.
// Rollback: Không áp dụng vì test không ghi DB.
func TestAuthMiddleware_IsAdminPath_ReturnsFalse_WhenPathIsNotAdminRoute(t *testing.T) {
	authMiddleware, _ := newTestAuthMiddleware()

	if authMiddleware.isAdminPath("/api/v1/movies") {
		t.Fatal("expected movies path not to be an admin path")
	}
}

// Test Case ID: P2_010
// Mục tiêu: RefreshToken cấp token mới khi Authorization Bearer token hợp lệ theo contract refresh.
// CheckDB: Không áp dụng vì test chỉ refresh JWT.
// Rollback: Không áp dụng vì test không ghi DB.
func TestAuthMiddleware_RefreshToken_ReturnsNewToken_WhenAuthorizationTokenIsValid(t *testing.T) {
	authMiddleware, jwtManager := newTestAuthMiddleware()
	validToken, err := jwtManager.GenerateToken("user-001", "user001@cinema.test", "customer")
	if err != nil {
		t.Fatalf("failed to generate valid token: %v", err)
	}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/api/auth/refresh", authMiddleware.RefreshToken())
	request := httptest.NewRequest(http.MethodPost, "/api/auth/refresh", nil)
	request.Header.Set("Authorization", "Bearer "+validToken)
	responseRecorder := httptest.NewRecorder()

	router.ServeHTTP(responseRecorder, request)

	if responseRecorder.Code != http.StatusOK {
		t.Fatalf("expected HTTP 200, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
	if !strings.Contains(responseRecorder.Body.String(), "token") {
		t.Fatalf("expected refreshed token in response, got %s", responseRecorder.Body.String())
	}
}

// Test Case ID: P2_011
// Mục tiêu: RefreshToken từ token sai bị từ chối với HTTP 401 và không cấp token mới.
// CheckDB: Không áp dụng vì test chỉ refresh JWT.
// Rollback: Không áp dụng vì test không ghi DB.
func TestAuthMiddleware_RefreshToken_ReturnsUnauthorized_WhenTokenIsInvalid(t *testing.T) {
	authMiddleware, _ := newTestAuthMiddleware()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/api/auth/refresh", authMiddleware.RefreshToken())
	request := httptest.NewRequest(http.MethodPost, "/api/auth/refresh", nil)
	request.Header.Set("Authorization", "Bearer bad")
	responseRecorder := httptest.NewRecorder()

	router.ServeHTTP(responseRecorder, request)

	if responseRecorder.Code != http.StatusUnauthorized {
		t.Fatalf("expected HTTP 401, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
}
