package services

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// Pure-function tests for BookingService helpers that have no external
// dependencies (no DB, no Redis, no gRPC). Maps to P4_001-003 and P4_008-010.

func TestBookingService_normalizePagination(t *testing.T) {
	s := &BookingService{}

	tests := []struct {
		caseID                string
		name                  string
		pageIn, sizeIn        int
		wantPage, wantSize    int
		wantLimit, wantOffset int
	}{
		// P4_001: Default — page=0,size=0 should fall back to page=1,size=10
		{"P4_001", "Default zero values fall back to defaults", 0, 0, 1, 10, 10, 0},

		// P4_002: NegativeValues — page=-1,size=-5 should fall back to defaults
		{"P4_002", "Negative values fall back to defaults", -1, -5, 1, 10, 10, 0},

		// P4_003: Boundary — size beyond max (100) is capped at 100
		{"P4_003", "Size larger than max is capped at 100", 1, 1000, 1, 100, 100, 0},

		// Sanity (not numbered in spec but verifies offset math)
		{"sanity-page2", "Page=2 size=5 → offset=5", 2, 5, 2, 5, 5, 5},
	}

	for _, tc := range tests {
		t.Run(tc.caseID+"_"+tc.name, func(t *testing.T) {
			page, size, limit, offset := s.normalizePagination(tc.pageIn, tc.sizeIn)
			assert.Equal(t, tc.wantPage, page, "page")
			assert.Equal(t, tc.wantSize, size, "size")
			assert.Equal(t, tc.wantLimit, limit, "limit")
			assert.Equal(t, tc.wantOffset, offset, "offset")
		})
	}
}

func TestBookingService_isValidStatus(t *testing.T) {
	s := &BookingService{}

	tests := []struct {
		caseID string
		name   string
		input  string
		want   bool
	}{
		// P4_008: Valid — known enum value
		{"P4_008a", "Valid PENDING", "PENDING", true},
		{"P4_008b", "Valid CONFIRMED", "CONFIRMED", true},
		{"P4_008c", "Valid CANCELLED", "CANCELLED", true},

		// P4_009: Invalid — unknown enum
		{"P4_009", "Invalid status", "FOO", false},

		// P4_010: Empty — empty string is not valid
		{"P4_010", "Empty string", "", false},

		// Sanity: case-sensitive
		{"sanity-lowercase", "Lowercase pending should not match", "pending", false},
	}

	for _, tc := range tests {
		t.Run(tc.caseID+"_"+tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, s.isValidStatus(tc.input))
		})
	}
}
