package middleware

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Pure-function tests for token-parsing helpers in middleware/auth.go.
// Maps to P4_089-094.

func TestExtractTokenFromHeaderString(t *testing.T) {
	tests := []struct {
		caseID   string
		name     string
		input    string
		wantTok  string
		wantErr  bool
	}{
		// P4_089: Bearer — well-formed header
		{"P4_089", "Bearer xxx returns xxx", "Bearer abc.def.ghi", "abc.def.ghi", false},

		// P4_090: NoBearer — missing prefix
		{"P4_090", "Missing Bearer prefix", "abc.def.ghi", "", true},

		// P4_091: Empty — empty string
		{"P4_091", "Empty string", "", "", true},

		// Sanity: just "Bearer" with no token
		{"sanity-bearer-only", "Bearer with no token", "Bearer", "", true},
		// Sanity: Bearer + null literal
		{"sanity-null", "Bearer null is rejected", "Bearer null", "", true},
		// Sanity: Bearer + whitespace token
		{"sanity-blank", "Bearer with whitespace token", "Bearer    ", "", true},
	}

	for _, tc := range tests {
		t.Run(tc.caseID+"_"+tc.name, func(t *testing.T) {
			tok, err := extractTokenFromHeaderString(tc.input)
			if tc.wantErr {
				assert.Error(t, err)
				assert.Empty(t, tok)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tc.wantTok, tok)
		})
	}
}

func TestParseJWTClaims(t *testing.T) {
	// P4_092: Valid — well-formed JWT yields claims
	t.Run("P4_092_Valid", func(t *testing.T) {
		claims := jwt.MapClaims{
			"userId": "u-123",
			"exp":    float64(time.Now().Add(time.Hour).Unix()),
		}
		token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
		signed, err := token.SignedString([]byte("test-secret"))
		require.NoError(t, err)

		parsed, err := parseJWTClaims(signed)
		require.NoError(t, err)
		assert.Equal(t, "u-123", parsed["userId"])
		assert.NotNil(t, parsed["exp"])
	})

	// P4_093: Malformed — string that is not a JWT
	t.Run("P4_093_Malformed", func(t *testing.T) {
		_, err := parseJWTClaims("a.b")
		assert.Error(t, err)
	})

	// P4_094: NoClaims — token with empty claims map still parses to empty MapClaims
	t.Run("P4_094_NoClaims", func(t *testing.T) {
		token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{})
		signed, err := token.SignedString([]byte("test-secret"))
		require.NoError(t, err)

		parsed, err := parseJWTClaims(signed)
		require.NoError(t, err)
		assert.NotNil(t, parsed)
		assert.Equal(t, 0, len(parsed))
	})
}
