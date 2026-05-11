package datastore

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Tests for internal/datastore/analytics.go (P4_078-083).

// P4_078 / P4_079 — GetRevenueByTime
func TestDatastore_GetRevenueByTime(t *testing.T) {
	t.Run("P4_078_Success", func(t *testing.T) {
		db, mock := newMockDB(t)
		now := time.Now().Truncate(24 * time.Hour)
		rows := sqlmock.NewRows([]string{"time_period", "total_revenue", "total_bookings", "avg_booking_value"}).
			AddRow(now, 1000.0, 5, 200.0).
			AddRow(now.Add(-24*time.Hour), 800.0, 4, 200.0)
		mock.ExpectQuery(`SELECT.*DATE_TRUNC.*FROM bookings.*CONFIRMED`).
			WillReturnRows(rows)

		got, err := GetRevenueByTime(context.Background(), db, "2026-01-01", "2026-12-31", 100)
		require.NoError(t, err)
		assert.Len(t, got, 2)
		assert.Equal(t, 1000.0, got[0].TotalRevenue)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("P4_079_EmptyRange", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectQuery(`SELECT.*DATE_TRUNC.*FROM bookings`).
			WillReturnRows(sqlmock.NewRows([]string{"time_period", "total_revenue", "total_bookings", "avg_booking_value"}))

		got, err := GetRevenueByTime(context.Background(), db, "2099-01-01", "2099-01-31", 100)
		require.NoError(t, err)
		assert.Empty(t, got)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

// P4_080 — GetRevenueByShowtime with showtimeId filter
func TestDatastore_GetRevenueByShowtime(t *testing.T) {
	t.Run("P4_080_WithFilter", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectQuery(`SELECT.*FROM bookings b.*JOIN tickets.*showtime_id = 's1'`).
			WillReturnRows(sqlmock.NewRows([]string{"showtime_id", "total_revenue", "total_bookings", "total_tickets"}).
				AddRow("s1", 500.0, 3, 9))

		got, err := GetRevenueByShowtime(context.Background(), db, "2026-01-01", "2026-12-31", "s1", 50)
		require.NoError(t, err)
		assert.Len(t, got, 1)
		assert.Equal(t, "s1", got[0].ShowtimeId)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

// P4_081 — GetRevenueByBookingType groups by booking_type
func TestDatastore_GetRevenueByBookingType(t *testing.T) {
	t.Run("P4_081_Success", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectQuery(`WITH booking_stats.*GROUP BY booking_type`).
			WillReturnRows(sqlmock.NewRows([]string{"booking_type", "total_revenue", "total_bookings", "percentage"}).
				AddRow("ONLINE", 800.0, 4, 80.0).
				AddRow("OFFLINE", 200.0, 1, 20.0))

		got, err := GetRevenueByBookingType(context.Background(), db, "2026-01-01", "2026-12-31")
		require.NoError(t, err)
		assert.Len(t, got, 2)
		assert.Equal(t, "ONLINE", got[0].BookingType)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

// P4_082 / P4_083 — GetTotalRevenue
func TestDatastore_GetTotalRevenue(t *testing.T) {
	t.Run("P4_082_Success", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectQuery(`SELECT.*COALESCE.*SUM.*FROM bookings.*CONFIRMED`).
			WillReturnRows(sqlmock.NewRows([]string{"sum"}).AddRow(1234.5))

		got, err := GetTotalRevenue(context.Background(), db, "2026-01-01", "2026-12-31")
		require.NoError(t, err)
		assert.Equal(t, 1234.5, got)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("P4_083_Zero", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectQuery(`SELECT.*COALESCE.*SUM.*FROM bookings`).
			WillReturnRows(sqlmock.NewRows([]string{"sum"}).AddRow(0.0))

		got, err := GetTotalRevenue(context.Background(), db, "2099-01-01", "2099-01-31")
		require.NoError(t, err)
		assert.Equal(t, 0.0, got)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}
