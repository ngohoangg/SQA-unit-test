package datastore

import (
	"context"
	"testing"

	"booking-service/internal/models"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Tests for internal/datastore/ticket.go (P4_068-075).

func ticketRows() *sqlmock.Rows {
	return sqlmock.NewRows([]string{"id", "booking_id", "showtime_id", "seat_id", "status", "created_at", "updated_at"})
}

// P4_068 / P4_069 — CreateTickets
func TestDatastore_CreateTickets(t *testing.T) {
	t.Run("P4_068_BulkInsert", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectQuery(`INSERT INTO "tickets"`).
			WillReturnRows(sqlmock.NewRows([]string{"created_at", "updated_at"}).
				AddRow(nil, nil).
				AddRow(nil, nil))

		err := CreateTickets(context.Background(), db, []*models.Ticket{
			{Id: "t1", BookingId: "b1", ShowtimeId: "s1", SeatId: "seat-1", Status: models.TicketStatusUnused},
			{Id: "t2", BookingId: "b1", ShowtimeId: "s1", SeatId: "seat-2", Status: models.TicketStatusUnused},
		})
		require.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("P4_069_Empty_NoOp", func(t *testing.T) {
		db, mock := newMockDB(t)
		// No expectation registered -> no SQL should be sent.
		err := CreateTickets(context.Background(), db, []*models.Ticket{})
		require.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

// P4_070 / P4_071 — GetTicketsByBookingId
func TestDatastore_GetTicketsByBookingId(t *testing.T) {
	t.Run("P4_070_Found", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectQuery(`SELECT .* FROM "tickets".*booking_id = 'b1'`).
			WillReturnRows(ticketRows().
				AddRow("t1", "b1", "s1", "seat-1", "UNUSED", nil, nil).
				AddRow("t2", "b1", "s1", "seat-2", "UNUSED", nil, nil))

		got, err := GetTicketsByBookingId(context.Background(), db, "b1")
		require.NoError(t, err)
		assert.Len(t, got, 2)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("P4_071_Empty", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectQuery(`SELECT .* FROM "tickets".*booking_id = 'new-b'`).
			WillReturnRows(ticketRows())

		got, err := GetTicketsByBookingId(context.Background(), db, "new-b")
		require.NoError(t, err)
		assert.Empty(t, got)
	})
}

// P4_072 — UpdateTicketStatus
func TestDatastore_UpdateTicketStatus(t *testing.T) {
	t.Run("P4_072_Success", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectExec(`UPDATE "tickets".*status = 'USED'.*id = 't1'`).
			WillReturnResult(sqlmock.NewResult(0, 1))

		err := UpdateTicketStatus(context.Background(), db, "t1", models.TicketStatusUsed)
		require.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

// P4_073 — GetBookedSeatsForShowtime
func TestDatastore_GetBookedSeatsForShowtime(t *testing.T) {
	t.Run("P4_073_WithSeats", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectQuery(`SELECT.*tickets.*JOIN.*bookings.*showtime_id = 's1'`).
			WillReturnRows(sqlmock.NewRows([]string{"seat_id", "booking_id"}).
				AddRow("seat-1", "b1").
				AddRow("seat-2", "b2"))

		got, err := GetBookedSeatsForShowtime(context.Background(), db, "s1")
		require.NoError(t, err)
		assert.Equal(t, "b1", got["seat-1"])
		assert.Equal(t, "b2", got["seat-2"])
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

// P4_074 — GetTicketById
func TestDatastore_GetTicketById(t *testing.T) {
	t.Run("P4_074_Found", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectQuery(`SELECT .* FROM "tickets".*id = 't1'`).
			WillReturnRows(ticketRows().
				AddRow("t1", "b1", "s1", "seat-1", "UNUSED", nil, nil))

		got, err := GetTicketById(context.Background(), db, "t1")
		require.NoError(t, err)
		assert.Equal(t, "t1", got.Id)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

// P4_075 — GetTicketsByShowtimeId
func TestDatastore_GetTicketsByShowtimeId(t *testing.T) {
	t.Run("P4_075_Success", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectQuery(`SELECT.*tickets.*JOIN.*bookings.*showtime_id = 's1'`).
			WillReturnRows(ticketRows().
				AddRow("t1", "b1", "s1", "seat-1", "UNUSED", nil, nil))

		got, err := GetTicketsByShowtimeId(context.Background(), db, "s1")
		require.NoError(t, err)
		assert.Len(t, got, 1)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}
