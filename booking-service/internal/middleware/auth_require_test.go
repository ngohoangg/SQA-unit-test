package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Tests for middleware/auth.go RequireAuth (P4_084-088).
// AuthService and caching.Cache are interfaces in production code, so we
// hand-roll thin fakes here rather than pulling in mocking codegen.

// fakeAuth implements AuthService.
type fakeAuth struct {
	called      bool
	status      int
	role        string
	permissions []string
	err         error
}

func (f *fakeAuth) Validate(_ context.Context, _ string) (int, string, []string, error) {
	f.called = true
	return f.status, f.role, f.permissions, f.err
}

// fakeCache implements caching.Cache via a small in-memory map. To keep the
// type assertions simple, Get copies into the target only when the key is
// present.
type fakeCache struct {
	store      map[string]TokenCacheData
	getErr     error
	setErr     error
	deletedKey string
}

func newFakeCache() *fakeCache { return &fakeCache{store: map[string]TokenCacheData{}} }

func (f *fakeCache) Get(_ context.Context, key string, target any) error {
	if f.getErr != nil {
		return f.getErr
	}
	v, ok := f.store[key]
	if !ok {
		return errors.New("not found")
	}
	dst, ok := target.(*TokenCacheData)
	if !ok {
		return errors.New("wrong target type for fake cache")
	}
	*dst = v
	return nil
}

func (f *fakeCache) Set(_ context.Context, key string, value any, _ time.Duration) error {
	if f.setErr != nil {
		return f.setErr
	}
	v, ok := value.(TokenCacheData)
	if !ok {
		return errors.New("wrong value type for fake cache")
	}
	f.store[key] = v
	return nil
}

func (f *fakeCache) Delete(_ context.Context, key string) error {
	delete(f.store, key)
	f.deletedKey = key
	return nil
}

// helper: build a JWT with the given userId and exp (unix seconds).
func makeJWT(t *testing.T, userId string, exp int64) string {
	t.Helper()
	claims := jwt.MapClaims{
		"userId": userId,
		"exp":    float64(exp),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString([]byte("test-secret"))
	require.NoError(t, err)
	return signed
}

// runRequest executes the middleware chain against an echo handler that
// records whether `next` was reached.
func runRequest(t *testing.T, header string, auth *fakeAuth, cache *fakeCache) (rec *httptest.ResponseRecorder, nextCalled *bool) {
	t.Helper()
	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	if header != "" {
		req.Header.Set("Authorization", header)
	}
	rec = httptest.NewRecorder()
	c := e.NewContext(req, rec)

	called := false
	nextCalled = &called
	next := func(c echo.Context) error {
		called = true
		return c.NoContent(http.StatusOK)
	}

	mw := RequireAuth(auth, cache)
	if err := mw(next)(c); err != nil {
		// echo handler errors are written via the recorder by Echo; ignore.
		_ = err
	}
	return rec, nextCalled
}

func TestRequireAuth(t *testing.T) {
	const userId = "u-123"

	// P4_084: ValidToken — cache hit, not expired → next is called, ctx vars set.
	t.Run("P4_084_ValidToken_cacheHit", func(t *testing.T) {
		cache := newFakeCache()
		token := "cached-token"
		cache.store["auth:token:"+token] = TokenCacheData{
			UserID:      userId,
			Role:        "customer",
			Permissions: []string{"booking.read"},
			ExpiresAt:   time.Now().Add(time.Hour).Unix(),
		}
		auth := &fakeAuth{} // must NOT be called

		rec, called := runRequest(t, "Bearer "+token, auth, cache)
		assert.True(t, *called, "next should be called")
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.False(t, auth.called, "auth.Validate must not be called on cache hit")
	})

	// P4_085: NoHeader — empty Authorization → 401.
	t.Run("P4_085_NoHeader", func(t *testing.T) {
		auth := &fakeAuth{}
		cache := newFakeCache()
		rec, called := runRequest(t, "", auth, cache)
		assert.False(t, *called)
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})

	// P4_086: InvalidFormat — header without Bearer prefix → 401.
	t.Run("P4_086_InvalidFormat", func(t *testing.T) {
		auth := &fakeAuth{}
		cache := newFakeCache()
		rec, called := runRequest(t, "bad", auth, cache)
		assert.False(t, *called)
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})

	// P4_087: CacheMiss_ParseJWT — empty cache, auth.Validate succeeds, JWT
	// parses, token is cached, next is called.
	t.Run("P4_087_CacheMiss_ParseJWT", func(t *testing.T) {
		cache := newFakeCache() // empty
		auth := &fakeAuth{
			status:      200,
			role:        "customer",
			permissions: []string{"booking.read"},
		}
		token := makeJWT(t, userId, time.Now().Add(time.Hour).Unix())

		rec, called := runRequest(t, "Bearer "+token, auth, cache)
		assert.True(t, *called)
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.True(t, auth.called)
		// Token should now be cached.
		_, ok := cache.store["auth:token:"+token]
		assert.True(t, ok, "token should have been cached after first validation")
	})

	// P4_088: ExpiredToken — auth.Validate returns an error, 401 returned.
	t.Run("P4_088_ExpiredToken_validationFails", func(t *testing.T) {
		cache := newFakeCache()
		auth := &fakeAuth{err: errors.New("token expired")}
		token := makeJWT(t, userId, time.Now().Add(-time.Hour).Unix())

		rec, called := runRequest(t, "Bearer "+token, auth, cache)
		assert.False(t, *called)
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})

	// Bonus: cache hit but ExpiresAt in past triggers Delete and re-validation.
	t.Run("CacheHit_butExpired_triggersRevalidation", func(t *testing.T) {
		cache := newFakeCache()
		token := makeJWT(t, userId, time.Now().Add(time.Hour).Unix())
		cache.store["auth:token:"+token] = TokenCacheData{
			UserID:    userId,
			ExpiresAt: time.Now().Add(-time.Hour).Unix(), // already expired
		}
		auth := &fakeAuth{
			status: 200,
			role:   "customer",
		}

		rec, called := runRequest(t, "Bearer "+token, auth, cache)
		assert.True(t, *called)
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.True(t, auth.called, "expired cache entry must force re-validation")
		assert.Equal(t, "auth:token:"+token, cache.deletedKey)
	})

	// Bonus: auth.Validate returns non-200 status → 403 Forbidden.
	t.Run("Validate_returnsNon200_returnsForbidden", func(t *testing.T) {
		cache := newFakeCache()
		auth := &fakeAuth{status: 403, role: "blocked"}
		token := makeJWT(t, userId, time.Now().Add(time.Hour).Unix())

		rec, called := runRequest(t, "Bearer "+token, auth, cache)
		assert.False(t, *called)
		assert.Equal(t, http.StatusForbidden, rec.Code)
	})
}
