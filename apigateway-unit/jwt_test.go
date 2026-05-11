package auth

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	testJWTSecret      = "p2-test-secret"
	testJWTUserID      = "user-p2-001"
	testJWTUserEmail   = "p2.user@cinema.test"
	testJWTUserRole    = "admin"
	testJWTExpiryHours = 24
)

func newTestJWTManager() *JWTManager {
	return NewJWTManager(testJWTSecret, testJWTExpiryHours)
}

func generateTokenWithExpiry(t *testing.T, secret string, expiresAt time.Time) string {
	t.Helper()

	claims := &Claims{
		UserID: testJWTUserID,
		Email:  testJWTUserEmail,
		Role:   testJWTUserRole,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(expiresAt),
			IssuedAt:  jwt.NewNumericDate(time.Now().Add(-1 * time.Hour)),
			NotBefore: jwt.NewNumericDate(time.Now().Add(-1 * time.Hour)),
			Issuer:    issuer,
		},
	}

	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("failed to generate test token: %v", err)
	}

	return token
}

func replaceLastCharacter(token string) string {
	if strings.HasSuffix(token, "a") {
		return token[:len(token)-1] + "b"
	}
	return token[:len(token)-1] + "a"
}

// Test Case ID: P2_115
// Mục tiêu: Khởi tạo JWT manager với secret và expiry hợp lệ.
// CheckDB: Không áp dụng vì test chỉ kiểm tra cấu hình JWT in-memory.
// Rollback: Không áp dụng vì test không ghi DB.
func TestJWTManager_NewJWTManager_ReturnsManager_WhenConfigIsValid(t *testing.T) {
	jwtManager := NewJWTManager(testJWTSecret, testJWTExpiryHours)

	if jwtManager == nil {
		t.Fatal("expected JWT manager to be initialized")
	}
	if string(jwtManager.secretKey) != testJWTSecret {
		t.Fatalf("expected secret %q, got %q", testJWTSecret, string(jwtManager.secretKey))
	}
	if jwtManager.expiry != testJWTExpiryHours*time.Hour {
		t.Fatalf("expected expiry %s, got %s", testJWTExpiryHours*time.Hour, jwtManager.expiry)
	}
}

// Test Case ID: P2_116
// Mục tiêu: Reject cấu hình JWT secret rỗng theo contract bảo mật.
// CheckDB: Không áp dụng vì test chỉ kiểm tra cấu hình JWT in-memory.
// Rollback: Không áp dụng vì test không ghi DB.
func TestJWTManager_NewJWTManager_RejectsEmptySecret_WhenSecretIsRequired(t *testing.T) {
	defer func() {
		if recovered := recover(); recovered == nil {
			t.Fatal("expected empty JWT secret to be rejected by panic or constructor error")
		}
	}()

	_ = NewJWTManager("", testJWTExpiryHours)
}

// Test Case ID: P2_117
// Mục tiêu: Sinh JWT hợp lệ có đủ userID, email, role, issuer và exp.
// CheckDB: Không áp dụng vì token được sinh và validate trong bộ nhớ.
// Rollback: Không áp dụng vì test không ghi DB.
func TestJWTManager_GenerateToken_ReturnsSignedTokenWithClaims_WhenInputIsValid(t *testing.T) {
	jwtManager := newTestJWTManager()

	tokenString, err := jwtManager.GenerateToken(testJWTUserID, testJWTUserEmail, testJWTUserRole)
	if err != nil {
		t.Fatalf("expected token generation to succeed, got: %v", err)
	}
	if len(strings.Split(tokenString, ".")) != 3 {
		t.Fatalf("expected JWT to have 3 segments, got token %q", tokenString)
	}

	claims, err := jwtManager.ValidateToken(tokenString)
	if err != nil {
		t.Fatalf("expected generated token to validate, got: %v", err)
	}
	if claims.UserID != testJWTUserID || claims.Email != testJWTUserEmail || claims.Role != testJWTUserRole {
		t.Fatalf("claims mismatch: got userID=%q email=%q role=%q", claims.UserID, claims.Email, claims.Role)
	}
	if claims.Issuer != issuer {
		t.Fatalf("expected issuer %q, got %q", issuer, claims.Issuer)
	}
}

// Test Case ID: P2_118
// Mục tiêu: Role là claim bắt buộc cho RBAC nên role rỗng phải bị reject.
// CheckDB: Không áp dụng vì test chỉ kiểm tra validation đầu vào JWT.
// Rollback: Không áp dụng vì test không ghi DB.
func TestJWTManager_GenerateToken_ReturnsError_WhenRoleIsEmpty(t *testing.T) {
	jwtManager := newTestJWTManager()

	tokenString, err := jwtManager.GenerateToken(testJWTUserID, testJWTUserEmail, "")
	if err == nil || tokenString != "" {
		t.Fatalf("expected empty role to be rejected, got token=%q err=%v", tokenString, err)
	}
}

// Test Case ID: P2_119
// Mục tiêu: Claim exp phải bằng thời điểm hiện tại cộng configured expiry, với tolerance nhỏ.
// CheckDB: Không áp dụng vì test chỉ decode JWT.
// Rollback: Không áp dụng vì test không ghi DB.
func TestJWTManager_GenerateToken_SetsExpiryClaim_WhenTokenIsCreated(t *testing.T) {
	jwtManager := newTestJWTManager()
	beforeGeneration := time.Now()

	tokenString, err := jwtManager.GenerateToken(testJWTUserID, testJWTUserEmail, testJWTUserRole)
	if err != nil {
		t.Fatalf("expected token generation to succeed, got: %v", err)
	}

	claims, err := jwtManager.ValidateToken(tokenString)
	if err != nil {
		t.Fatalf("expected generated token to validate, got: %v", err)
	}

	expectedMinExpiry := beforeGeneration.Add(testJWTExpiryHours * time.Hour).Add(-5 * time.Second)
	expectedMaxExpiry := beforeGeneration.Add(testJWTExpiryHours * time.Hour).Add(5 * time.Second)
	if claims.ExpiresAt == nil || claims.ExpiresAt.Time.Before(expectedMinExpiry) || claims.ExpiresAt.Time.After(expectedMaxExpiry) {
		t.Fatalf("expected exp between %s and %s, got %v", expectedMinExpiry, expectedMaxExpiry, claims.ExpiresAt)
	}
}

// Test Case ID: P2_120
// Mục tiêu: Validate token hợp lệ trả claims đầy đủ và không lỗi.
// CheckDB: Không áp dụng vì test chỉ validate JWT.
// Rollback: Không áp dụng vì test không ghi DB.
func TestJWTManager_ValidateToken_ReturnsClaims_WhenTokenIsValid(t *testing.T) {
	jwtManager := newTestJWTManager()
	tokenString, err := jwtManager.GenerateToken(testJWTUserID, testJWTUserEmail, testJWTUserRole)
	if err != nil {
		t.Fatalf("failed to generate valid token: %v", err)
	}

	claims, err := jwtManager.ValidateToken(tokenString)
	if err != nil {
		t.Fatalf("expected valid token, got: %v", err)
	}
	if claims.UserID == "" || claims.Email == "" || claims.Role == "" || claims.ExpiresAt == nil {
		t.Fatalf("expected complete claims, got %+v", claims)
	}
}

// Test Case ID: P2_121
// Mục tiêu: Token hết hạn phải trả ErrTokenExpired và không được xem là hợp lệ.
// CheckDB: Không áp dụng vì test chỉ validate JWT.
// Rollback: Không áp dụng vì test không ghi DB.
func TestJWTManager_ValidateToken_ReturnsExpiredError_WhenTokenExpired(t *testing.T) {
	jwtManager := newTestJWTManager()
	expiredToken := generateTokenWithExpiry(t, testJWTSecret, time.Now().Add(-1*time.Hour))

	claims, err := jwtManager.ValidateToken(expiredToken)
	if !errors.Is(err, ErrTokenExpired) {
		t.Fatalf("expected ErrTokenExpired, got claims=%+v err=%v", claims, err)
	}
}

// Test Case ID: P2_122
// Mục tiêu: Token bị sửa signature phải bị reject.
// CheckDB: Không áp dụng vì test chỉ validate JWT.
// Rollback: Không áp dụng vì test không ghi DB.
func TestJWTManager_ValidateToken_ReturnsInvalidError_WhenSignatureIsTampered(t *testing.T) {
	jwtManager := newTestJWTManager()
	tokenString, err := jwtManager.GenerateToken(testJWTUserID, testJWTUserEmail, testJWTUserRole)
	if err != nil {
		t.Fatalf("failed to generate valid token: %v", err)
	}

	claims, err := jwtManager.ValidateToken(replaceLastCharacter(tokenString))
	if !errors.Is(err, ErrTokenInvalid) {
		t.Fatalf("expected ErrTokenInvalid, got claims=%+v err=%v", claims, err)
	}
}

// Test Case ID: P2_123
// Mục tiêu: Token ký bằng secret khác không được validate thành công.
// CheckDB: Không áp dụng vì test chỉ validate JWT.
// Rollback: Không áp dụng vì test không ghi DB.
func TestJWTManager_ValidateToken_ReturnsInvalidError_WhenSignedWithWrongSecret(t *testing.T) {
	jwtManager := newTestJWTManager()
	tokenFromDifferentSecret := generateTokenWithExpiry(t, "different-secret", time.Now().Add(time.Hour))

	claims, err := jwtManager.ValidateToken(tokenFromDifferentSecret)
	if !errors.Is(err, ErrTokenInvalid) {
		t.Fatalf("expected ErrTokenInvalid, got claims=%+v err=%v", claims, err)
	}
}

// Test Case ID: P2_124
// Mục tiêu: Token malformed phải trả lỗi rõ ràng và không panic.
// CheckDB: Không áp dụng vì test chỉ validate JWT.
// Rollback: Không áp dụng vì test không ghi DB.
func TestJWTManager_ValidateToken_ReturnsInvalidError_WhenTokenIsMalformed(t *testing.T) {
	jwtManager := newTestJWTManager()

	claims, err := jwtManager.ValidateToken("random")
	if !errors.Is(err, ErrTokenInvalid) {
		t.Fatalf("expected ErrTokenInvalid, got claims=%+v err=%v", claims, err)
	}
}

// Test Case ID: P2_125
// Mục tiêu: Refresh token còn hạn cấp token mới giữ đúng identity và role.
// CheckDB: Không áp dụng vì test chỉ refresh JWT trong bộ nhớ.
// Rollback: Không áp dụng vì test không ghi DB.
func TestJWTManager_RefreshToken_ReturnsNewToken_WhenTokenIsValid(t *testing.T) {
	jwtManager := newTestJWTManager()
	tokenString, err := jwtManager.GenerateToken(testJWTUserID, testJWTUserEmail, testJWTUserRole)
	if err != nil {
		t.Fatalf("failed to generate valid token: %v", err)
	}

	newTokenString, err := jwtManager.RefreshToken(tokenString)
	if err != nil {
		t.Fatalf("expected refresh to succeed, got: %v", err)
	}

	claims, err := jwtManager.ValidateToken(newTokenString)
	if err != nil {
		t.Fatalf("expected refreshed token to validate, got: %v", err)
	}
	if claims.UserID != testJWTUserID || claims.Email != testJWTUserEmail || claims.Role != testJWTUserRole {
		t.Fatalf("refreshed claims mismatch: %+v", claims)
	}
}

// Test Case ID: P2_126
// Mục tiêu: Token vừa hết hạn trong refresh window được cấp token mới, ngoài window bị reject.
// CheckDB: Không áp dụng vì test chỉ refresh JWT trong bộ nhớ.
// Rollback: Không áp dụng vì test không ghi DB.
func TestJWTManager_RefreshToken_ReturnsNewToken_WhenExpiredInsideRefreshWindow(t *testing.T) {
	jwtManager := newTestJWTManager()
	expiredInsideRefreshWindow := generateTokenWithExpiry(t, testJWTSecret, time.Now().Add(-1*time.Hour))

	defer func() {
		if recovered := recover(); recovered != nil {
			t.Fatalf("expected refresh to handle expired token without panic, got panic: %v", recovered)
		}
	}()

	newTokenString, err := jwtManager.RefreshToken(expiredInsideRefreshWindow)
	if err != nil {
		t.Fatalf("expected expired token inside refresh window to be refreshed, got: %v", err)
	}
	if newTokenString == "" {
		t.Fatal("expected refreshed token string, got empty string")
	}
}

// Test Case ID: P2_127
// Mục tiêu: Refresh token sai phải trả error và không cấp token mới.
// CheckDB: Không áp dụng vì test chỉ refresh JWT trong bộ nhớ.
// Rollback: Không áp dụng vì test không ghi DB.
func TestJWTManager_RefreshToken_ReturnsError_WhenTokenIsInvalid(t *testing.T) {
	jwtManager := newTestJWTManager()

	newTokenString, err := jwtManager.RefreshToken("bad")
	if err == nil || newTokenString != "" {
		t.Fatalf("expected invalid token refresh to fail, got token=%q err=%v", newTokenString, err)
	}
}

// Test Case ID: P2_128
// Mục tiêu: ExtractTokenFromHeader trích token từ format Bearer chuẩn.
// CheckDB: Không áp dụng vì test chỉ xử lý chuỗi header.
// Rollback: Không áp dụng vì test không ghi DB.
func TestExtractTokenFromHeader_ReturnsToken_WhenHeaderUsesBearerFormat(t *testing.T) {
	extractedToken, err := ExtractTokenFromHeader("Bearer xxx.yyy.zzz")
	if err != nil {
		t.Fatalf("expected bearer header to be parsed, got: %v", err)
	}
	if extractedToken != "xxx.yyy.zzz" {
		t.Fatalf("expected token %q, got %q", "xxx.yyy.zzz", extractedToken)
	}
}

// Test Case ID: P2_129
// Mục tiêu: Header thiếu scheme Bearer phải bị reject.
// CheckDB: Không áp dụng vì test chỉ xử lý chuỗi header.
// Rollback: Không áp dụng vì test không ghi DB.
func TestExtractTokenFromHeader_ReturnsInvalidError_WhenBearerPrefixIsMissing(t *testing.T) {
	extractedToken, err := ExtractTokenFromHeader("xxx.yyy.zzz")
	if !errors.Is(err, ErrTokenInvalid) || extractedToken != "" {
		t.Fatalf("expected ErrTokenInvalid and empty token, got token=%q err=%v", extractedToken, err)
	}
}

// Test Case ID: P2_130
// Mục tiêu: Header rỗng phải trả lỗi missing/invalid theo schema chuẩn.
// CheckDB: Không áp dụng vì test chỉ xử lý chuỗi header.
// Rollback: Không áp dụng vì test không ghi DB.
func TestExtractTokenFromHeader_ReturnsMissingError_WhenHeaderIsEmpty(t *testing.T) {
	extractedToken, err := ExtractTokenFromHeader("")
	if !errors.Is(err, ErrTokenMissing) || extractedToken != "" {
		t.Fatalf("expected ErrTokenMissing and empty token, got token=%q err=%v", extractedToken, err)
	}
}

// Test Case ID: P2_131
// Mục tiêu: Auth scheme Bearer được xử lý case-insensitive theo chuẩn HTTP auth.
// CheckDB: Không áp dụng vì test chỉ xử lý chuỗi header.
// Rollback: Không áp dụng vì test không ghi DB.
func TestExtractTokenFromHeader_ReturnsToken_WhenBearerSchemeIsLowercase(t *testing.T) {
	extractedToken, err := ExtractTokenFromHeader("bearer xxx.yyy")
	if err != nil {
		t.Fatalf("expected lowercase bearer scheme to be accepted, got: %v", err)
	}
	if extractedToken != "xxx.yyy" {
		t.Fatalf("expected token %q, got %q", "xxx.yyy", extractedToken)
	}
}
