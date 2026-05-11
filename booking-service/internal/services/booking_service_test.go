package services

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"booking-service/internal/models"
	"booking-service/proto/pb"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Tests for BookingService methods that need DB + Redis + gRPC mocks
// (Phase E). Maps to: P4_004-007, P4_011, P4_014, P4_015-019, P4_025-038.

func bookingRows() *sqlmock.Rows {
	return sqlmock.NewRows([]string{"id", "user_id", "showtime_id", "total_amount", "status", "staff_id", "booking_type", "created_at", "updated_at"})
}

// ---------------------------------------------------------------------------
// GetUserBookings — P4_004-007
// ---------------------------------------------------------------------------

func TestBookingService_GetUserBookings(t *testing.T) {
	ctx := context.Background()

	// P4_004: Success — returns enriched booking history list with total.
	t.Run("P4_004_Success", func(t *testing.T) {
		db, mockDB := newMockBunDB(t)
		mockDB.ExpectQuery(`SELECT .* FROM "bookings".*user_id = 'u1'`).
			WillReturnRows(bookingRows().
				AddRow("b1", "u1", "s1", 100.0, "PENDING", "", "ONLINE", nil, nil).
				AddRow("b2", "u1", "s2", 200.0, "CONFIRMED", "", "ONLINE", nil, nil))

		movie := &fakeMovieClient{
			getShowtimesFn: func(_ context.Context, ids []string) ([]*pb.ShowtimeData, error) {
				return []*pb.ShowtimeData{
					{Id: "s1", MovieTitle: "Inception", ShowtimeDate: "2026-05-08", ShowtimeTime: "19:00"},
					{Id: "s2", MovieTitle: "Tenet", ShowtimeDate: "2026-05-09", ShowtimeTime: "20:00"},
				}, nil
			},
		}

		s := &BookingService{db: db, roDb: db, movieClient: movie}

		got, total, err := s.GetUserBookings(ctx, "u1", 1, 10, "")
		require.NoError(t, err)
		assert.Len(t, got, 2)
		assert.Equal(t, 0, total) // total only set when status filter is given
		assert.Equal(t, "Inception", got[0].MovieTitle)
	})

	// P4_005: EmptyResult — new user has no bookings.
	t.Run("P4_005_EmptyResult", func(t *testing.T) {
		db, mockDB := newMockBunDB(t)
		mockDB.ExpectQuery(`SELECT .* FROM "bookings"`).WillReturnRows(bookingRows())
		movie := &fakeMovieClient{}

		s := &BookingService{db: db, roDb: db, movieClient: movie}
		got, total, err := s.GetUserBookings(ctx, "new-user", 1, 10, "")
		require.NoError(t, err)
		assert.Empty(t, got)
		assert.Equal(t, 0, total)
	})

	// P4_006: FilterStatus — status filter triggers status query + count.
	t.Run("P4_006_FilterStatus", func(t *testing.T) {
		db, mockDB := newMockBunDB(t)
		mockDB.ExpectQuery(`SELECT .* FROM "bookings".*status = 'CONFIRMED'`).
			WillReturnRows(bookingRows().AddRow("b1", "u1", "s1", 100.0, "CONFIRMED", "", "ONLINE", nil, nil))
		mockDB.ExpectQuery(`SELECT count\(\*\) FROM "bookings".*status = 'CONFIRMED'`).
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))

		movie := &fakeMovieClient{
			getShowtimesFn: func(_ context.Context, _ []string) ([]*pb.ShowtimeData, error) {
				return []*pb.ShowtimeData{}, nil
			},
		}
		s := &BookingService{db: db, roDb: db, movieClient: movie}

		got, total, err := s.GetUserBookings(ctx, "u1", 1, 10, "CONFIRMED")
		require.NoError(t, err)
		assert.Len(t, got, 1)
		assert.Equal(t, 1, total)
	})

	// P4_007: InvalidStatus — invalid status string is ignored, falls back to
	// the unfiltered query path (no status WHERE clause).
	t.Run("P4_007_InvalidStatus_ignored", func(t *testing.T) {
		db, mockDB := newMockBunDB(t)
		mockDB.ExpectQuery(`SELECT .* FROM "bookings"`).WillReturnRows(bookingRows())
		movie := &fakeMovieClient{}
		s := &BookingService{db: db, roDb: db, movieClient: movie}

		_, _, err := s.GetUserBookings(ctx, "u1", 1, 10, "BAD")
		require.NoError(t, err)
	})

	// P4_107: DBError — datastore query fails → service propagates the error so
	// the handler can return UC18 exception "Không thể hiển thị lịch sử đặt vé".
	t.Run("P4_107_DBError_propagates", func(t *testing.T) {
		db, mockDB := newMockBunDB(t)
		mockDB.ExpectQuery(`SELECT .* FROM "bookings"`).
			WillReturnError(errors.New("connection refused"))
		movie := &fakeMovieClient{}
		s := &BookingService{db: db, roDb: db, movieClient: movie}

		_, _, err := s.GetUserBookings(ctx, "u1", 1, 10, "")
		require.Error(t, err)
	})
}

// ---------------------------------------------------------------------------
// checkSeatAvailability — P4_011 (AllAvailable), P4_014 (LockedBySelf)
// (Redis-only paths P4_012/013 are in booking_redis_test.go)
// ---------------------------------------------------------------------------

func TestBookingService_checkSeatAvailability_DBPaths(t *testing.T) {
	ctx := context.Background()

	t.Run("P4_011_AllAvailable", func(t *testing.T) {
		rc, _ := newMiniRedisClient(t)
		db, mockDB := newMockBunDB(t)
		// No locks in Redis. Then datastore.GetBookedSeatsForShowtime is called.
		mockDB.ExpectQuery(`SELECT.*tickets.*JOIN.*bookings.*showtime_id = 'show-1'`).
			WillReturnRows(sqlmock.NewRows([]string{"seat_id", "booking_id"})) // no booked seats

		s := &BookingService{redisClient: rc, db: db, roDb: db}
		err := s.checkSeatAvailability(ctx, "show-1", []string{"seat-1", "seat-2"}, "user-1")
		assert.NoError(t, err)
	})

	t.Run("P4_014_LockedBySelf_passesRedis", func(t *testing.T) {
		rc, _ := newMiniRedisClient(t)
		// Pre-set concurrent_lock owned by THIS user.
		k := fmt.Sprintf("seat:concurrent_lock:%s:%s", "show-1", "seat-1")
		require.NoError(t, rc.Set(ctx, k, "user-1", 0).Err())

		db, mockDB := newMockBunDB(t)
		mockDB.ExpectQuery(`SELECT.*tickets.*JOIN.*bookings`).
			WillReturnRows(sqlmock.NewRows([]string{"seat_id", "booking_id"}))

		s := &BookingService{redisClient: rc, db: db, roDb: db}
		err := s.checkSeatAvailability(ctx, "show-1", []string{"seat-1"}, "user-1")
		assert.NoError(t, err, "self-lock should not block availability")
	})
}

// ---------------------------------------------------------------------------
// CreateBooking — P4_015-019
// ---------------------------------------------------------------------------

func TestBookingService_CreateBooking(t *testing.T) {
	ctx := context.Background()

	makeService := func(t *testing.T) (*BookingService, sqlmock.Sqlmock, *fakeMovieClient, *fakeOutboxClient) {
		t.Helper()
		rc, _ := newMiniRedisClient(t)
		db, mockDB := newMockBunDB(t)
		movie := &fakeMovieClient{}
		outbox := &fakeOutboxClient{}
		s := &BookingService{
			redisClient:  rc,
			db:           db,
			roDb:         db,
			movieClient:  movie,
			outboxClient: outbox,
		}
		return s, mockDB, movie, outbox
	}

	// P4_015: Success — happy path: no locks, prices match, insert succeeds.
	t.Run("P4_015_Success", func(t *testing.T) {
		s, mockDB, movie, outbox := makeService(t)

		// availability check: no booked seats
		mockDB.ExpectQuery(`SELECT.*tickets.*JOIN.*bookings.*showtime_id = 'show-1'`).
			WillReturnRows(sqlmock.NewRows([]string{"seat_id", "booking_id"}))

		// movie prices
		movie.getSeatsWithPriceFn = func(_ context.Context, _ string, _ []string) (*pb.GetSeatsWithPriceResponse, error) {
			return &pb.GetSeatsWithPriceResponse{
				Success:     true,
				TotalAmount: 200.0,
				Data: []*pb.SeatPriceData{
					{SeatId: "seat-1", Available: true, Price: 100, SeatNumber: "A1"},
					{SeatId: "seat-2", Available: true, Price: 100, SeatNumber: "A2"},
				},
			}, nil
		}

		// Tx -> insert
		mockDB.ExpectBegin()
		mockDB.ExpectQuery(`INSERT INTO "bookings"`).
			WillReturnRows(sqlmock.NewRows([]string{"created_at", "updated_at"}).AddRow(nil, nil))
		mockDB.ExpectCommit()

		booking, err := s.CreateBooking(ctx, "u1", "show-1", []string{"seat-1", "seat-2"}, 200, models.BookingTypeOnline)
		require.NoError(t, err)
		require.NotNil(t, booking)
		assert.Equal(t, models.BookingStatusPending, booking.Status)
		assert.Equal(t, 200.0, booking.TotalAmount)
		assert.Len(t, outbox.calls, 1, "outbox event must be emitted")
		assert.Equal(t, string(models.EventTypeBookingCreated), outbox.calls[0].EventType)
	})

	// P4_016: SeatTaken — datastore reports seat already booked.
	t.Run("P4_016_SeatTaken", func(t *testing.T) {
		s, mockDB, _, _ := makeService(t)
		mockDB.ExpectQuery(`SELECT.*tickets.*JOIN.*bookings`).
			WillReturnRows(sqlmock.NewRows([]string{"seat_id", "booking_id"}).AddRow("seat-1", "other-b"))

		_, err := s.CreateBooking(ctx, "u1", "show-1", []string{"seat-1"}, 100, models.BookingTypeOnline)
		assert.ErrorIs(t, err, ErrSeatAlreadyBooked)
	})

	// P4_017: InvalidShowtime — movieClient.GetSeatsWithPrice returns error.
	t.Run("P4_017_InvalidShowtime", func(t *testing.T) {
		s, mockDB, movie, _ := makeService(t)
		mockDB.ExpectQuery(`SELECT.*tickets.*JOIN.*bookings`).
			WillReturnRows(sqlmock.NewRows([]string{"seat_id", "booking_id"}))
		movie.getSeatsWithPriceFn = func(_ context.Context, _ string, _ []string) (*pb.GetSeatsWithPriceResponse, error) {
			return nil, errors.New("showtime not found")
		}

		_, err := s.CreateBooking(ctx, "u1", "bad", []string{"seat-1"}, 100, models.BookingTypeOnline)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "failed to validate seat prices")
	})

	// P4_018: AmountMismatch — client total differs from expected.
	t.Run("P4_018_AmountMismatch", func(t *testing.T) {
		s, mockDB, movie, _ := makeService(t)
		mockDB.ExpectQuery(`SELECT.*tickets.*JOIN.*bookings`).
			WillReturnRows(sqlmock.NewRows([]string{"seat_id", "booking_id"}))
		movie.getSeatsWithPriceFn = func(_ context.Context, _ string, _ []string) (*pb.GetSeatsWithPriceResponse, error) {
			return &pb.GetSeatsWithPriceResponse{
				Success:     true,
				TotalAmount: 200.0,
				Data: []*pb.SeatPriceData{
					{SeatId: "seat-1", Available: true, Price: 100, SeatNumber: "A1"},
					{SeatId: "seat-2", Available: true, Price: 100, SeatNumber: "A2"},
				},
			}, nil
		}

		_, err := s.CreateBooking(ctx, "u1", "show-1", []string{"seat-1", "seat-2"}, 50, models.BookingTypeOnline)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "invalid total amount")
	})

	// P4_019: ShowtimeStarted — modelled here as a seat marked unavailable
	// (the production code rejects unavailable seats with a similar error).
	t.Run("P4_019_SeatUnavailable", func(t *testing.T) {
		s, mockDB, movie, _ := makeService(t)
		mockDB.ExpectQuery(`SELECT.*tickets.*JOIN.*bookings`).
			WillReturnRows(sqlmock.NewRows([]string{"seat_id", "booking_id"}))
		movie.getSeatsWithPriceFn = func(_ context.Context, _ string, _ []string) (*pb.GetSeatsWithPriceResponse, error) {
			return &pb.GetSeatsWithPriceResponse{
				Success:     true,
				TotalAmount: 100.0,
				Data: []*pb.SeatPriceData{
					{SeatId: "seat-1", Available: false, SeatNumber: "A1"},
				},
			}, nil
		}

		_, err := s.CreateBooking(ctx, "u1", "show-1", []string{"seat-1"}, 100, models.BookingTypeOnline)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "is not available")
	})
}

// ---------------------------------------------------------------------------
// GetBookingByID — P4_025-026
// ---------------------------------------------------------------------------

func TestBookingService_GetBookingByID(t *testing.T) {
	ctx := context.Background()

	t.Run("P4_025_Success", func(t *testing.T) {
		db, mockDB := newMockBunDB(t)
		mockDB.ExpectQuery(`SELECT .* FROM "bookings".*id = 'b1'`).
			WillReturnRows(bookingRows().AddRow("b1", "u1", "s1", 100.0, "PENDING", "", "ONLINE", nil, nil))

		s := &BookingService{db: db, roDb: db}
		got, err := s.GetBookingByID(ctx, "b1")
		require.NoError(t, err)
		assert.Equal(t, "b1", got.Id)
	})

	t.Run("P4_026_NotFound", func(t *testing.T) {
		db, mockDB := newMockBunDB(t)
		mockDB.ExpectQuery(`SELECT .* FROM "bookings".*id = 'bad'`).
			WillReturnRows(bookingRows()) // empty

		s := &BookingService{db: db, roDb: db}
		got, err := s.GetBookingByID(ctx, "bad")
		assert.ErrorIs(t, err, ErrBookingNotFound)
		assert.Nil(t, got)
	})
}

// ---------------------------------------------------------------------------
// UpdateBookingStatus — P4_027-030
// ---------------------------------------------------------------------------

func TestBookingService_UpdateBookingStatus(t *testing.T) {
	ctx := context.Background()

	t.Run("P4_027_PendingToConfirmed", func(t *testing.T) {
		db, mockDB := newMockBunDB(t)
		mockDB.ExpectExec(`UPDATE "bookings".*status = 'CONFIRMED'.*id = 'b1'`).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mockDB.ExpectQuery(`SELECT .* FROM "bookings".*id = 'b1'`).
			WillReturnRows(bookingRows().AddRow("b1", "u1", "s1", 100.0, "CONFIRMED", "", "ONLINE", nil, nil))

		s := &BookingService{db: db, roDb: db}
		userId, err := s.UpdateBookingStatus(ctx, "b1", "CONFIRMED")
		require.NoError(t, err)
		assert.Equal(t, "u1", userId)
	})

	t.Run("P4_028_PendingToCancelled", func(t *testing.T) {
		db, mockDB := newMockBunDB(t)
		mockDB.ExpectExec(`UPDATE "bookings".*status = 'CANCELLED'`).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mockDB.ExpectQuery(`SELECT .* FROM "bookings".*id = 'b1'`).
			WillReturnRows(bookingRows().AddRow("b1", "u1", "s1", 100.0, "CANCELLED", "", "ONLINE", nil, nil))

		s := &BookingService{db: db, roDb: db}
		_, err := s.UpdateBookingStatus(ctx, "b1", "CANCELLED")
		require.NoError(t, err)
	})

	// P4_029: InvalidTransition — current implementation does not enforce
	// state-machine transitions; any unknown status is rejected by
	// isValidStatus, but PENDING<->CONFIRMED transitions both succeed at
	// service level. We assert the implemented behaviour: invalid status
	// string is rejected.
	t.Run("P4_029_InvalidStatusString", func(t *testing.T) {
		db, _ := newMockBunDB(t)
		s := &BookingService{db: db, roDb: db}
		_, err := s.UpdateBookingStatus(ctx, "b1", "WEIRD")
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "invalid booking status")
	})

	// P4_116: Strict state-machine theo UC3 (báo cáo ĐATN). Booking flow:
	// PENDING → CONFIRMED hoặc PENDING → CANCELLED. Không cho phép quay
	// ngược CONFIRMED → PENDING (audit risk: làm mất dấu booking đã xác
	// nhận). Theo requirement, transition không hợp lệ phải trả error.
	// Code hiện không kiểm transition → test này sẽ FAIL → dev cần bổ sung.
	t.Run("P4_116_InvalidTransition_ConfirmedToPending_ShouldFail", func(t *testing.T) {
		db, mockDB := newMockBunDB(t)
		// Code chạy UPDATE trước, rồi mới SELECT để lấy userId.
		// Để test cô lập transition rule, ta cho cả 2 mock đều thành công —
		// nếu code trả nil error nghĩa là CHƯA kiểm transition → test FAIL.
		mockDB.ExpectExec(`UPDATE "bookings"`).WillReturnResult(sqlmock.NewResult(0, 1))
		mockDB.ExpectQuery(`SELECT .* FROM "bookings"`).
			WillReturnRows(bookingRows().AddRow("b1", "u1", "s1", 100.0, "CONFIRMED", "", "ONLINE", nil, nil))

		s := &BookingService{db: db, roDb: db}
		_, err := s.UpdateBookingStatus(ctx, "b1", "PENDING")
		assert.Error(t, err,
			"UC3 — transition CONFIRMED→PENDING không hợp lệ, phải trả error")
	})

	// P4_030: AlreadyCancelled — calling cancel again is idempotent at
	// service level (just runs UPDATE again, returns user id).
	t.Run("P4_030_AlreadyCancelled_idempotent", func(t *testing.T) {
		db, mockDB := newMockBunDB(t)
		mockDB.ExpectExec(`UPDATE "bookings"`).WillReturnResult(sqlmock.NewResult(0, 1))
		mockDB.ExpectQuery(`SELECT .* FROM "bookings"`).
			WillReturnRows(bookingRows().AddRow("b1", "u1", "s1", 100.0, "CANCELLED", "", "ONLINE", nil, nil))

		s := &BookingService{db: db, roDb: db}
		_, err := s.UpdateBookingStatus(ctx, "b1", "CANCELLED")
		assert.NoError(t, err)
	})
}

// ---------------------------------------------------------------------------
// CreateTicketsForBooking — P4_031-032
// ---------------------------------------------------------------------------

func TestBookingService_CreateTicketsForBooking(t *testing.T) {
	ctx := context.Background()

	t.Run("P4_031_Success", func(t *testing.T) {
		db, mockDB := newMockBunDB(t)
		mockDB.ExpectQuery(`INSERT INTO "tickets"`).
			WillReturnRows(sqlmock.NewRows([]string{"created_at", "updated_at"}).
				AddRow(nil, nil).AddRow(nil, nil))

		s := &BookingService{db: db}
		count, err := s.CreateTicketsForBooking(ctx, "b1", "s1", []string{"seat-1", "seat-2"})
		require.NoError(t, err)
		assert.Equal(t, 2, count)
	})

	t.Run("P4_032_DuplicateCall_returnsError", func(t *testing.T) {
		db, mockDB := newMockBunDB(t)
		mockDB.ExpectQuery(`INSERT INTO "tickets"`).
			WillReturnError(errors.New("unique constraint violation"))

		s := &BookingService{db: db}
		count, err := s.CreateTicketsForBooking(ctx, "b1", "s1", []string{"seat-1"})
		assert.Error(t, err)
		assert.Equal(t, 0, count)
	})
}

// ---------------------------------------------------------------------------
// CreateTicketsWithDetails — P4_033
// ---------------------------------------------------------------------------

func TestBookingService_CreateTicketsWithDetails(t *testing.T) {
	ctx := context.Background()

	t.Run("P4_033_Success", func(t *testing.T) {
		db, mockDB := newMockBunDB(t)

		// 1) Get booking by id
		mockDB.ExpectQuery(`SELECT .* FROM "bookings".*id = 'b1'`).
			WillReturnRows(bookingRows().AddRow("b1", "u1", "s1", 100.0, "PENDING", "", "ONLINE", nil, nil))
		// 2) Insert tickets
		mockDB.ExpectQuery(`INSERT INTO "tickets"`).
			WillReturnRows(sqlmock.NewRows([]string{"created_at", "updated_at"}).AddRow(nil, nil))

		movie := &fakeMovieClient{
			getShowtimeFn: func(_ context.Context, id string) (*pb.ShowtimeData, error) {
				return &pb.ShowtimeData{
					Id:           id,
					MovieTitle:   "Inception",
					ShowtimeDate: "2026-05-08",
					ShowtimeTime: "19:00",
				}, nil
			},
			getSeatDetailsFn: func(_ context.Context, ids []string) ([]*pb.SeatDetailData, error) {
				return []*pb.SeatDetailData{
					{SeatId: ids[0], SeatRow: "A", SeatNumber: 1, SeatType: "STANDARD"},
				}, nil
			},
		}

		s := &BookingService{db: db, roDb: db, movieClient: movie}
		result, count, err := s.CreateTicketsWithDetails(ctx, "b1", []string{"seat-1"})
		require.NoError(t, err)
		assert.Equal(t, 1, count)
		require.NotNil(t, result)
		assert.Equal(t, "Inception", result.Showtime.MovieName)
		assert.Len(t, result.Seats, 1)
		assert.Equal(t, "A", result.Seats[0].SeatRow)
	})
}

// ---------------------------------------------------------------------------
// SearchTickets — P4_034-035
// ---------------------------------------------------------------------------

func TestBookingService_SearchTickets(t *testing.T) {
	ctx := context.Background()

	t.Run("P4_034_ByBookingId_Success", func(t *testing.T) {
		db, mockDB := newMockBunDB(t)
		// GetBookingByIdWithTickets: SELECT booking + SELECT tickets relation
		mockDB.ExpectQuery(`SELECT .* FROM "bookings".*id = 'b1'`).
			WillReturnRows(bookingRows().AddRow("b1", "u1", "s1", 100.0, "PENDING", "", "ONLINE", nil, nil))
		mockDB.ExpectQuery(`SELECT .* FROM "tickets".*booking_id`).
			WillReturnRows(sqlmock.NewRows([]string{"id", "booking_id", "showtime_id", "seat_id", "status", "created_at", "updated_at"}).
				AddRow("t1", "b1", "s1", "seat-1", "UNUSED", nil, nil))

		movie := &fakeMovieClient{
			getShowtimesFn: func(_ context.Context, _ []string) ([]*pb.ShowtimeData, error) {
				return []*pb.ShowtimeData{{Id: "s1", MovieTitle: "Inception"}}, nil
			},
			getSeatDetailsFn: func(_ context.Context, _ []string) ([]*pb.SeatDetailData, error) {
				return []*pb.SeatDetailData{{SeatId: "seat-1", SeatRow: "A", SeatNumber: 1, SeatType: "STANDARD"}}, nil
			},
		}

		s := &BookingService{db: db, roDb: db, movieClient: movie}
		got, err := s.SearchTickets(ctx, "b1", "")
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "t1", got[0].Id)
		assert.Equal(t, "Inception", got[0].MovieTitle)
	})

	t.Run("P4_035_BookingNotFound", func(t *testing.T) {
		db, mockDB := newMockBunDB(t)
		// First query (booking lookup) returns nothing -> bun returns sql.ErrNoRows
		mockDB.ExpectQuery(`SELECT .* FROM "bookings".*id = 'bad'`).
			WillReturnRows(bookingRows())

		s := &BookingService{db: db, roDb: db}
		got, err := s.SearchTickets(ctx, "bad", "")
		assert.Error(t, err)
		assert.Nil(t, got)
	})
}

// ---------------------------------------------------------------------------
// MarkTicketAsUsed — P4_036-038
// ---------------------------------------------------------------------------

func TestBookingService_MarkTicketAsUsed(t *testing.T) {
	ctx := context.Background()

	t.Run("P4_036_Success", func(t *testing.T) {
		db, mockDB := newMockBunDB(t)
		mockDB.ExpectQuery(`SELECT .* FROM "tickets".*id = 't1'`).
			WillReturnRows(sqlmock.NewRows([]string{"id", "booking_id", "showtime_id", "seat_id", "status", "created_at", "updated_at"}).
				AddRow("t1", "b1", "s1", "seat-1", "UNUSED", nil, nil))
		mockDB.ExpectExec(`UPDATE "tickets".*status = 'USED'.*id = 't1'`).
			WillReturnResult(sqlmock.NewResult(0, 1))

		s := &BookingService{db: db}
		err := s.MarkTicketAsUsed(ctx, "t1")
		require.NoError(t, err)
	})

	// P4_037: AlreadyUsed — current code does not check ticket.Status, just
	// updates again. Document the implemented (idempotent) behaviour.
	t.Run("P4_037_AlreadyUsed_idempotent", func(t *testing.T) {
		db, mockDB := newMockBunDB(t)
		mockDB.ExpectQuery(`SELECT .* FROM "tickets".*id = 't1'`).
			WillReturnRows(sqlmock.NewRows([]string{"id", "booking_id", "showtime_id", "seat_id", "status", "created_at", "updated_at"}).
				AddRow("t1", "b1", "s1", "seat-1", "USED", nil, nil))
		mockDB.ExpectExec(`UPDATE "tickets".*status = 'USED'`).
			WillReturnResult(sqlmock.NewResult(0, 1))

		s := &BookingService{db: db}
		err := s.MarkTicketAsUsed(ctx, "t1")
		assert.NoError(t, err)
	})

	t.Run("P4_038_NotFound_returnsError", func(t *testing.T) {
		db, mockDB := newMockBunDB(t)
		mockDB.ExpectQuery(`SELECT .* FROM "tickets".*id = 'bad'`).
			WillReturnError(errors.New("sql: no rows in result set"))

		s := &BookingService{db: db}
		err := s.MarkTicketAsUsed(ctx, "bad")
		assert.Error(t, err)
	})

	t.Run("EmptyTicketID_returnsInvalidData", func(t *testing.T) {
		s := &BookingService{}
		err := s.MarkTicketAsUsed(ctx, "")
		assert.ErrorIs(t, err, ErrInvalidBookingData)
	})

	// P4_117: Strict — UC20 Xuất vé yêu cầu mỗi vé chỉ được mark used 1 lần
	// (tránh rủi ro audit: nhân viên xuất 2 lần cho 1 vé). Theo requirement,
	// mark vé đã USED phải trả error "ticket already used".
	// Code hiện idempotent (P4_037 ghi nhận hành vi này). Test P4_117 viết
	// theo requirement → sẽ FAIL trên code hiện tại → bug cần dev fix.
	t.Run("P4_117_AlreadyUsed_ShouldReturnError", func(t *testing.T) {
		db, mockDB := newMockBunDB(t)
		mockDB.ExpectQuery(`SELECT .* FROM "tickets".*id = 't1'`).
			WillReturnRows(sqlmock.NewRows([]string{"id", "booking_id", "showtime_id", "seat_id", "status", "created_at", "updated_at"}).
				AddRow("t1", "b1", "s1", "seat-1", "USED", nil, nil))
		// Code hiện vẫn chạy UPDATE thêm lần nữa
		mockDB.ExpectExec(`UPDATE "tickets"`).
			WillReturnResult(sqlmock.NewResult(0, 1))

		s := &BookingService{db: db}
		err := s.MarkTicketAsUsed(ctx, "t1")
		assert.Error(t, err,
			"UC20 — vé đã USED không được mark lại (rủi ro audit: xuất vé 2 lần)")
	})
}
