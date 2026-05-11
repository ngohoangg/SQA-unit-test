package datastore

import (
	"context"
	"errors"
	"testing"

	"booking-service/internal/models"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Tests for internal/datastore/booking.go (P4_053-067).
//
// Note: bun's pgdialect inlines argument values directly into the SQL string
// it sends to database/sql (no $N placeholders reach sqlmock). Therefore
// arguments are asserted by embedding expected literals into the regex
// pattern, not via WithArgs(...).

func newBookingRows() *sqlmock.Rows {
	return sqlmock.NewRows([]string{"id", "user_id", "showtime_id", "total_amount", "status", "staff_id", "booking_type", "created_at", "updated_at"})
}

// P4_053 / P4_054 / P4_055 — GetBookingsByUserId
func TestDatastore_GetBookingsByUserId(t *testing.T) {
	t.Run("P4_053_Success", func(t *testing.T) {
		db, mock := newMockDB(t)
		rows := newBookingRows().
			AddRow("b1", "u1", "s1", 100.0, "PENDING", "", "ONLINE", nil, nil).
			AddRow("b2", "u1", "s1", 150.0, "CONFIRMED", "", "ONLINE", nil, nil)
		mock.ExpectQuery(`SELECT .* FROM "bookings".*user_id = 'u1'.*PENDING.*CONFIRMED.*CANCELLED`).
			WillReturnRows(rows)

		bookings, err := GetBookingsByUserId(context.Background(), db, "u1", 10, 0)
		require.NoError(t, err)
		assert.Len(t, bookings, 2)
		assert.Equal(t, "b1", bookings[0].Id)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("P4_054_Empty", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectQuery(`SELECT .* FROM "bookings".*user_id = 'new-user'`).
			WillReturnRows(newBookingRows())

		bookings, err := GetBookingsByUserId(context.Background(), db, "new-user", 10, 0)
		require.NoError(t, err)
		assert.Empty(t, bookings)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("P4_055_Pagination_offset10", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectQuery(`SELECT .* FROM "bookings".*OFFSET 10`).
			WillReturnRows(newBookingRows())

		_, err := GetBookingsByUserId(context.Background(), db, "u1", 10, 10)
		require.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

// P4_056 — GetBookingsByUserIdAndStatus filters by status.
func TestDatastore_GetBookingsByUserIdAndStatus(t *testing.T) {
	t.Run("P4_056_FilterByStatus", func(t *testing.T) {
		db, mock := newMockDB(t)
		rows := newBookingRows().
			AddRow("b1", "u1", "s1", 100.0, "CONFIRMED", "", "ONLINE", nil, nil)
		mock.ExpectQuery(`SELECT .* FROM "bookings".*user_id = 'u1'.*status = 'CONFIRMED'`).
			WillReturnRows(rows)

		got, err := GetBookingsByUserIdAndStatus(context.Background(), db, "u1", models.BookingStatusConfirmed, 10, 0)
		require.NoError(t, err)
		assert.Len(t, got, 1)
		assert.Equal(t, models.BookingStatusConfirmed, got[0].Status)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

// P4_057 — GetTotalBookingsByUserIdAndStatus returns count.
func TestDatastore_GetTotalBookingsByUserIdAndStatus(t *testing.T) {
	t.Run("P4_057_Count", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectQuery(`SELECT count\(\*\) FROM "bookings".*user_id = 'u1'.*status = 'CONFIRMED'`).
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(7))

		count, err := GetTotalBookingsByUserIdAndStatus(context.Background(), db, "u1", models.BookingStatusConfirmed)
		require.NoError(t, err)
		assert.Equal(t, 7, count)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

// P4_058 / P4_059 — GetBookingById
func TestDatastore_GetBookingById(t *testing.T) {
	t.Run("P4_058_Found", func(t *testing.T) {
		db, mock := newMockDB(t)
		rows := newBookingRows().
			AddRow("b1", "u1", "s1", 100.0, "PENDING", "", "ONLINE", nil, nil)
		mock.ExpectQuery(`SELECT .* FROM "bookings".*id = 'b1'`).
			WillReturnRows(rows)

		got, err := GetBookingById(context.Background(), db, "b1")
		require.NoError(t, err)
		assert.Equal(t, "b1", got.Id)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("P4_059_NotFound", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectQuery(`SELECT .* FROM "bookings".*id = 'bad'`).
			WillReturnRows(newBookingRows()) // empty result -> bun returns sql.ErrNoRows

		got, err := GetBookingById(context.Background(), db, "bad")
		assert.Error(t, err)
		assert.Nil(t, got)
	})
}

// P4_060 — GetBookingByIdWithTickets relation is loaded.
func TestDatastore_GetBookingByIdWithTickets(t *testing.T) {
	t.Run("P4_060_BookingWithTickets", func(t *testing.T) {
		db, mock := newMockDB(t)

		mock.ExpectQuery(`SELECT .* FROM "bookings".*id = 'b1'`).
			WillReturnRows(newBookingRows().AddRow("b1", "u1", "s1", 100.0, "PENDING", "", "ONLINE", nil, nil))

		ticketRows := sqlmock.NewRows([]string{"id", "booking_id", "showtime_id", "seat_id", "status", "created_at", "updated_at"}).
			AddRow("t1", "b1", "s1", "seat-1", "UNUSED", nil, nil).
			AddRow("t2", "b1", "s1", "seat-2", "UNUSED", nil, nil)
		mock.ExpectQuery(`SELECT .* FROM "tickets".*booking_id`).
			WillReturnRows(ticketRows)

		got, err := GetBookingByIdWithTickets(context.Background(), db, "b1")
		require.NoError(t, err)
		assert.Equal(t, "b1", got.Id)
		assert.Len(t, got.Ticket, 2)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

// P4_061 — GetBookingsByIds (batch)
func TestDatastore_GetBookingsByIds(t *testing.T) {
	t.Run("P4_061_Batch", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectQuery(`SELECT .* FROM "bookings".*id IN \('b1', 'b2'\)`).
			WillReturnRows(newBookingRows().
				AddRow("b1", "u1", "s1", 100.0, "PENDING", "", "ONLINE", nil, nil).
				AddRow("b2", "u1", "s2", 200.0, "PENDING", "", "ONLINE", nil, nil))

		got, err := GetBookingsByIds(context.Background(), db, []string{"b1", "b2"})
		require.NoError(t, err)
		assert.Len(t, got, 2)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("EmptyIDs_returnsEmptySlice_noQuery", func(t *testing.T) {
		db, mock := newMockDB(t)
		got, err := GetBookingsByIds(context.Background(), db, []string{})
		require.NoError(t, err)
		assert.Empty(t, got)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

// P4_062 / P4_063 — CreateBooking
func TestDatastore_CreateBooking(t *testing.T) {
	t.Run("P4_062_Success", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectQuery(`INSERT INTO "bookings"`).
			WillReturnRows(sqlmock.NewRows([]string{"created_at", "updated_at"}).AddRow(nil, nil))

		err := CreateBooking(context.Background(), db, &models.Booking{
			Id:          "b1",
			UserId:      "u1",
			ShowtimeId:  "s1",
			TotalAmount: 100.0,
			Status:      models.BookingStatusPending,
			BookingType: models.BookingTypeOnline,
		})
		require.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("P4_063_DuplicateID_returnsError", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectQuery(`INSERT INTO "bookings"`).
			WillReturnError(errors.New("duplicate key value violates unique constraint"))

		err := CreateBooking(context.Background(), db, &models.Booking{
			Id:          "b1",
			UserId:      "u1",
			ShowtimeId:  "s1",
			TotalAmount: 100.0,
			Status:      models.BookingStatusPending,
			BookingType: models.BookingTypeOnline,
		})
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "failed to create booking")
	})
}

// P4_064 / P4_065 — UpdateBookingStatus
func TestDatastore_UpdateBookingStatus(t *testing.T) {
	t.Run("P4_064_Success", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectExec(`UPDATE "bookings".*status = 'CONFIRMED'.*id = 'b1'`).
			WillReturnResult(sqlmock.NewResult(0, 1))

		err := UpdateBookingStatus(context.Background(), db, "b1", models.BookingStatusConfirmed)
		require.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("P4_065_NotFound_zeroRowsAffected", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectExec(`UPDATE "bookings".*id = 'missing'`).
			WillReturnResult(sqlmock.NewResult(0, 0))

		err := UpdateBookingStatus(context.Background(), db, "missing", models.BookingStatusConfirmed)
		// Implementation does not treat 0-rows as error; document the behaviour.
		assert.NoError(t, err)
	})

	t.Run("DBError", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectExec(`UPDATE "bookings"`).
			WillReturnError(errors.New("connection closed"))

		err := UpdateBookingStatus(context.Background(), db, "b1", models.BookingStatusConfirmed)
		assert.Error(t, err)
	})
}

// P4_066 — GetBookingsByShowtimeId
func TestDatastore_GetBookingsByShowtimeId(t *testing.T) {
	t.Run("P4_066_WithBookings", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectQuery(`SELECT .* FROM "bookings".*showtime_id = 's1'`).
			WillReturnRows(newBookingRows().
				AddRow("b1", "u1", "s1", 100.0, "PENDING", "", "ONLINE", nil, nil))

		got, err := GetBookingsByShowtimeId(context.Background(), db, "s1", 10, 0)
		require.NoError(t, err)
		assert.Len(t, got, 1)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

// P4_067 — CountBookingsByShowtimeId
func TestDatastore_CountBookingsByShowtimeId(t *testing.T) {
	t.Run("P4_067_Count", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectQuery(`SELECT count\(\*\) FROM "bookings".*showtime_id = 's1'`).
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(3))

		got, err := CountBookingsByShowtimeId(context.Background(), db, "s1")
		require.NoError(t, err)
		assert.Equal(t, 3, got)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}
