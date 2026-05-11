package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"booking-service/internal/models"
	"booking-service/internal/services"
	"booking-service/internal/types"

	"github.com/labstack/echo/v4"
	"github.com/samber/do"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Tests for BookingHandler (P4_039-047). Uses the do injector to provide a
// fake BookingServiceI; httptest exercises the HTTP code paths.

// ---------------------------------------------------------------------------
// fake BookingServiceI used by these handler tests
// ---------------------------------------------------------------------------

type fakeBookingService struct {
	getUserBookingsFn          func(ctx context.Context, userId string, page, size int, status string) ([]*types.BookingHistory, int, error)
	createBookingFn            func(ctx context.Context, userId string, showtimeId string, seatIds []string, totalAmount int, bookingType models.BookingType) (*models.Booking, error)
	getBookingByIDFn           func(ctx context.Context, bookingId string) (*models.Booking, error)
	updateBookingStatusFn      func(ctx context.Context, bookingId string, status string) (string, error)
	createTicketsForBookingFn  func(ctx context.Context, bookingId, showtimeId string, seatIds []string) (int, error)
	createTicketsWithDetailsFn func(ctx context.Context, bookingId string, seatIds []string) (*services.BookingDetailsResult, int, error)
	searchTicketsFn            func(ctx context.Context, bookingId, showtimeId string) ([]*types.TicketWithBookingInfo, error)
	markTicketAsUsedFn         func(ctx context.Context, ticketId string) error
}

var _ services.BookingServiceI = (*fakeBookingService)(nil)

func (f *fakeBookingService) GetUserBookings(ctx context.Context, userId string, page, size int, status string) ([]*types.BookingHistory, int, error) {
	if f.getUserBookingsFn != nil {
		return f.getUserBookingsFn(ctx, userId, page, size, status)
	}
	return nil, 0, errors.New("not stubbed")
}
func (f *fakeBookingService) CreateBooking(ctx context.Context, userId string, showtimeId string, seatIds []string, totalAmount int, bookingType models.BookingType) (*models.Booking, error) {
	if f.createBookingFn != nil {
		return f.createBookingFn(ctx, userId, showtimeId, seatIds, totalAmount, bookingType)
	}
	return nil, errors.New("not stubbed")
}
func (f *fakeBookingService) GetBookingByID(ctx context.Context, bookingId string) (*models.Booking, error) {
	if f.getBookingByIDFn != nil {
		return f.getBookingByIDFn(ctx, bookingId)
	}
	return nil, errors.New("not stubbed")
}
func (f *fakeBookingService) UpdateBookingStatus(ctx context.Context, bookingId string, status string) (string, error) {
	if f.updateBookingStatusFn != nil {
		return f.updateBookingStatusFn(ctx, bookingId, status)
	}
	return "", errors.New("not stubbed")
}
func (f *fakeBookingService) CreateTicketsForBooking(ctx context.Context, bookingId, showtimeId string, seatIds []string) (int, error) {
	if f.createTicketsForBookingFn != nil {
		return f.createTicketsForBookingFn(ctx, bookingId, showtimeId, seatIds)
	}
	return 0, errors.New("not stubbed")
}
func (f *fakeBookingService) CreateTicketsWithDetails(ctx context.Context, bookingId string, seatIds []string) (*services.BookingDetailsResult, int, error) {
	if f.createTicketsWithDetailsFn != nil {
		return f.createTicketsWithDetailsFn(ctx, bookingId, seatIds)
	}
	return nil, 0, errors.New("not stubbed")
}
func (f *fakeBookingService) SearchTickets(ctx context.Context, bookingId, showtimeId string) ([]*types.TicketWithBookingInfo, error) {
	if f.searchTicketsFn != nil {
		return f.searchTicketsFn(ctx, bookingId, showtimeId)
	}
	return nil, errors.New("not stubbed")
}
func (f *fakeBookingService) MarkTicketAsUsed(ctx context.Context, ticketId string) error {
	if f.markTicketAsUsedFn != nil {
		return f.markTicketAsUsedFn(ctx, ticketId)
	}
	return errors.New("not stubbed")
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

// newHandlerWithFake wires a fake BookingServiceI into a fresh do injector
// and returns a BookingHandler ready for tests.
func newHandlerWithFake(t *testing.T, fake *fakeBookingService) *BookingHandler {
	t.Helper()
	injector := do.New()
	do.ProvideValue[services.BookingServiceI](injector, fake)
	h, err := NewBookingHandler(injector)
	require.NoError(t, err)
	return h
}

// newCtx builds an echo.Context with optional body, query, and authenticated
// user id stored at "user_id" (matching what RequireAuth sets).
func newCtx(t *testing.T, method, path, body string, queryParams map[string]string, userId, role string) (echo.Context, *httptest.ResponseRecorder) {
	t.Helper()
	e := echo.New()

	url := path
	if len(queryParams) > 0 {
		parts := make([]string, 0, len(queryParams))
		for k, v := range queryParams {
			parts = append(parts, k+"="+v)
		}
		url = path + "?" + strings.Join(parts, "&")
	}

	var req *http.Request
	if body != "" {
		req = httptest.NewRequest(method, url, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	} else {
		req = httptest.NewRequest(method, url, nil)
	}
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	if userId != "" {
		c.Set("user_id", userId)
	}
	if role != "" {
		c.Set("userRole", role)
	}
	return c, rec
}

// ---------------------------------------------------------------------------
// CreateBooking handler — P4_039-041
// ---------------------------------------------------------------------------

func TestHandler_CreateBooking(t *testing.T) {
	t.Run("P4_039_Success", func(t *testing.T) {
		fake := &fakeBookingService{
			createBookingFn: func(_ context.Context, userId, showtimeId string, seatIds []string, totalAmount int, bookingType models.BookingType) (*models.Booking, error) {
				assert.Equal(t, "u1", userId)
				assert.Equal(t, "11111111-1111-1111-1111-111111111111", showtimeId)
				return &models.Booking{Id: "b1", UserId: userId, ShowtimeId: showtimeId, TotalAmount: 200, Status: models.BookingStatusPending, BookingType: bookingType}, nil
			},
		}
		h := newHandlerWithFake(t, fake)

		body := `{"showtime_id":"11111111-1111-1111-1111-111111111111","seat_ids":["22222222-2222-2222-2222-222222222222"],"total_amount":200,"booking_type":"ONLINE"}`
		c, rec := newCtx(t, http.MethodPost, "/api/v1/bookings", body, nil, "u1", "customer")

		require.NoError(t, h.CreateBooking(c))
		assert.Equal(t, http.StatusOK, rec.Code) // success returns 200 SuccessWithMessage

		var resp map[string]interface{}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		assert.Equal(t, "Booking created successfully", resp["message"])
	})

	t.Run("P4_040_NoAuth_returns401", func(t *testing.T) {
		fake := &fakeBookingService{}
		h := newHandlerWithFake(t, fake)

		body := `{"showtime_id":"x","seat_ids":["y"],"total_amount":200}`
		// userId="" simulates RequireAuth not having set the context. The
		// handler does c.Get("user_id").(string) which panics if the value
		// is missing, so set to empty string explicitly.
		c, rec := newCtx(t, http.MethodPost, "/api/v1/bookings", body, nil, "", "")
		// To exercise the empty-userId branch, we explicitly set "" in ctx.
		c.Set("user_id", "")

		require.NoError(t, h.CreateBooking(c))
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})

	t.Run("P4_041_InvalidBody", func(t *testing.T) {
		fake := &fakeBookingService{}
		h := newHandlerWithFake(t, fake)

		// Malformed JSON
		c, rec := newCtx(t, http.MethodPost, "/api/v1/bookings", "{not-json}", nil, "u1", "customer")
		require.NoError(t, h.CreateBooking(c))
		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})

	// P4_105: RBAC — booking_type=OFFLINE requires staff/admin role; a customer
	// must receive 403 (UC15 Bán vé tại quầy + NFR Bảo mật phân quyền).
	t.Run("P4_105_OFFLINE_AsCustomer_Forbidden", func(t *testing.T) {
		fake := &fakeBookingService{
			createBookingFn: func(_ context.Context, _ string, _ string, _ []string, _ int, _ models.BookingType) (*models.Booking, error) {
				t.Fatal("CreateBooking must NOT be called when role check fails")
				return nil, nil
			},
		}
		h := newHandlerWithFake(t, fake)

		body := `{"showtime_id":"11111111-1111-1111-1111-111111111111","seat_ids":["22222222-2222-2222-2222-222222222222"],"total_amount":200,"booking_type":"OFFLINE"}`
		c, rec := newCtx(t, http.MethodPost, "/api/v1/bookings", body, nil, "u1", "customer")

		require.NoError(t, h.CreateBooking(c))
		assert.Equal(t, http.StatusForbidden, rec.Code)
	})

	// P4_106: RBAC — booking_type=OFFLINE allowed for ticket_staff role
	// (UC15 Bán vé tại quầy happy path).
	t.Run("P4_106_OFFLINE_AsStaff_Success", func(t *testing.T) {
		fake := &fakeBookingService{
			createBookingFn: func(_ context.Context, userId, showtimeId string, seatIds []string, totalAmount int, bookingType models.BookingType) (*models.Booking, error) {
				assert.Equal(t, models.BookingTypeOffline, bookingType)
				return &models.Booking{Id: "b2", UserId: userId, ShowtimeId: showtimeId, TotalAmount: float64(totalAmount), Status: models.BookingStatusPending, BookingType: bookingType}, nil
			},
		}
		h := newHandlerWithFake(t, fake)

		body := `{"showtime_id":"11111111-1111-1111-1111-111111111111","seat_ids":["22222222-2222-2222-2222-222222222222"],"total_amount":200,"booking_type":"OFFLINE"}`
		c, rec := newCtx(t, http.MethodPost, "/api/v1/bookings", body, nil, "staff-1", "ticket_staff")

		require.NoError(t, h.CreateBooking(c))
		assert.Equal(t, http.StatusOK, rec.Code)
	})

	// P4_115: BookingType enum validation — Bảng 21 báo cáo ĐATN định nghĩa
	// booking_type ∈ {ONLINE, OFFLINE}. Theo requirement, mọi giá trị ngoài
	// enum phải bị reject ngay ở HTTP layer với HTTP 400.
	// Đây là test STRICT theo requirement (không theo hành vi hiện tại của
	// code). Code hiện chỉ uppercase mà không validate enum → test này sẽ FAIL
	// cho đến khi dev bổ sung validation. Đó là cách test đúng đắn để báo bug.
	t.Run("P4_115_InvalidBookingType_ShouldReturn400", func(t *testing.T) {
		fake := &fakeBookingService{
			createBookingFn: func(_ context.Context, _ string, _ string, _ []string, _ int, _ models.BookingType) (*models.Booking, error) {
				t.Fatal("Service must NOT be called when booking_type is outside enum")
				return nil, nil
			},
		}
		h := newHandlerWithFake(t, fake)

		body := `{"showtime_id":"11111111-1111-1111-1111-111111111111","seat_ids":["22222222-2222-2222-2222-222222222222"],"total_amount":200,"booking_type":"FOO"}`
		c, rec := newCtx(t, http.MethodPost, "/api/v1/bookings", body, nil, "u1", "customer")

		require.NoError(t, h.CreateBooking(c))
		assert.Equal(t, http.StatusBadRequest, rec.Code,
			"Bảng 21 — booking_type ngoài enum {ONLINE, OFFLINE} phải bị reject (HTTP 400)")
	})

	// P4_108: BookingType normalization — lowercase "online" must reach the
	// service as the canonical "ONLINE" enum value (Bảng 21 — domain field
	// "hình thức đặt vé" must be one of {ONLINE, OFFLINE}).
	t.Run("P4_108_BookingTypeNormalizedToUppercase", func(t *testing.T) {
		var receivedType models.BookingType
		fake := &fakeBookingService{
			createBookingFn: func(_ context.Context, userId, showtimeId string, seatIds []string, totalAmount int, bookingType models.BookingType) (*models.Booking, error) {
				receivedType = bookingType
				return &models.Booking{Id: "b3", UserId: userId, ShowtimeId: showtimeId, TotalAmount: float64(totalAmount), BookingType: bookingType}, nil
			},
		}
		h := newHandlerWithFake(t, fake)

		body := `{"showtime_id":"11111111-1111-1111-1111-111111111111","seat_ids":["22222222-2222-2222-2222-222222222222"],"total_amount":200,"booking_type":"online"}`
		c, rec := newCtx(t, http.MethodPost, "/api/v1/bookings", body, nil, "u1", "customer")

		require.NoError(t, h.CreateBooking(c))
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, models.BookingTypeOnline, receivedType, "lowercase booking_type must be normalized to uppercase")
	})
}

// ---------------------------------------------------------------------------
// GetBookings handler — P4_042-043 (was named GetUserBookingsHandler in spec)
// ---------------------------------------------------------------------------

func TestHandler_GetBookings(t *testing.T) {
	t.Run("P4_042_Success", func(t *testing.T) {
		fake := &fakeBookingService{
			getUserBookingsFn: func(_ context.Context, userId string, page, size int, status string) ([]*types.BookingHistory, int, error) {
				assert.Equal(t, "u1", userId)
				return []*types.BookingHistory{{Id: "b1", UserId: userId, ShowtimeId: "s1"}}, 1, nil
			},
		}
		h := newHandlerWithFake(t, fake)

		c, rec := newCtx(t, http.MethodGet, "/api/v1/bookings/me", "", nil, "u1", "customer")
		require.NoError(t, h.GetBookings(c))
		assert.Equal(t, http.StatusOK, rec.Code)

		var resp map[string]interface{}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		assert.Equal(t, "Bookings fetched successfully", resp["message"])
	})

	t.Run("P4_043_Pagination", func(t *testing.T) {
		var receivedPage, receivedSize int
		fake := &fakeBookingService{
			getUserBookingsFn: func(_ context.Context, _ string, page, size int, _ string) ([]*types.BookingHistory, int, error) {
				receivedPage = page
				receivedSize = size
				return []*types.BookingHistory{}, 0, nil
			},
		}
		h := newHandlerWithFake(t, fake)

		c, rec := newCtx(t, http.MethodGet, "/api/v1/bookings/me", "", map[string]string{"page": "2", "size": "5"}, "u1", "customer")
		require.NoError(t, h.GetBookings(c))
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, 2, receivedPage)
		assert.Equal(t, 5, receivedSize)
	})
}

// ---------------------------------------------------------------------------
// GetBookingByID handler — P4_046-047
// ---------------------------------------------------------------------------

func TestHandler_GetBookingByID(t *testing.T) {
	t.Run("P4_046_Success", func(t *testing.T) {
		fake := &fakeBookingService{
			getBookingByIDFn: func(_ context.Context, id string) (*models.Booking, error) {
				return &models.Booking{Id: id, UserId: "u1", ShowtimeId: "s1"}, nil
			},
		}
		h := newHandlerWithFake(t, fake)

		c, rec := newCtx(t, http.MethodGet, "/api/v1/bookings/b1", "", nil, "u1", "customer")
		c.SetParamNames("id")
		c.SetParamValues("b1")

		require.NoError(t, h.GetBookingByID(c))
		assert.Equal(t, http.StatusOK, rec.Code)
	})

	t.Run("P4_047_NotFound", func(t *testing.T) {
		fake := &fakeBookingService{
			getBookingByIDFn: func(_ context.Context, _ string) (*models.Booking, error) {
				return nil, services.ErrBookingNotFound
			},
		}
		h := newHandlerWithFake(t, fake)

		c, rec := newCtx(t, http.MethodGet, "/api/v1/bookings/bad", "", nil, "u1", "customer")
		c.SetParamNames("id")
		c.SetParamValues("bad")

		require.NoError(t, h.GetBookingByID(c))
		assert.Equal(t, http.StatusNotFound, rec.Code)
	})

	t.Run("EmptyID_returns400", func(t *testing.T) {
		fake := &fakeBookingService{}
		h := newHandlerWithFake(t, fake)

		c, rec := newCtx(t, http.MethodGet, "/api/v1/bookings/", "", nil, "u1", "customer")
		c.SetParamNames("id")
		c.SetParamValues("")

		require.NoError(t, h.GetBookingByID(c))
		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})
}

// ---------------------------------------------------------------------------
// CancelBooking — P4_044-045
//
// The spec mentions a CancelBookingHandler at PATCH /bookings/:id/cancel,
// but the current code does not expose that handler — cancellation goes via
// the gRPC UpdateBookingStatus RPC. We document this gap and verify it via
// MarkTicketAsUsed (the ticket-lifecycle equivalent on the same handler).
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// SearchTickets handler — covers BookingHandler.SearchTickets which delegates
// to BookingService.SearchTickets. Two sub-tests: happy path + service error.
// ---------------------------------------------------------------------------

func TestHandler_SearchTickets(t *testing.T) {
	t.Run("Success_byBookingId", func(t *testing.T) {
		fake := &fakeBookingService{
			searchTicketsFn: func(_ context.Context, bookingId, showtimeId string) ([]*types.TicketWithBookingInfo, error) {
				assert.Equal(t, "b1", bookingId)
				assert.Equal(t, "", showtimeId)
				return []*types.TicketWithBookingInfo{{Id: "t1", BookingId: bookingId, SeatId: "s1"}}, nil
			},
		}
		h := newHandlerWithFake(t, fake)

		c, rec := newCtx(t, http.MethodGet, "/api/v1/tickets/search", "", map[string]string{"booking_id": "b1"}, "u1", "customer")
		require.NoError(t, h.SearchTickets(c))
		assert.Equal(t, http.StatusOK, rec.Code)

		var resp map[string]interface{}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		assert.Equal(t, "Tickets fetched successfully", resp["message"])
	})

	t.Run("ServiceError_returns500", func(t *testing.T) {
		fake := &fakeBookingService{
			searchTicketsFn: func(_ context.Context, _, _ string) ([]*types.TicketWithBookingInfo, error) {
				return nil, errors.New("db connection refused")
			},
		}
		h := newHandlerWithFake(t, fake)

		c, rec := newCtx(t, http.MethodGet, "/api/v1/tickets/search", "", map[string]string{"booking_id": "b1"}, "u1", "customer")
		require.NoError(t, h.SearchTickets(c))
		assert.NotEqual(t, http.StatusOK, rec.Code)
	})
}

func TestHandler_MarkTicketAsUsed(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		fake := &fakeBookingService{
			markTicketAsUsedFn: func(_ context.Context, _ string) error { return nil },
		}
		h := newHandlerWithFake(t, fake)

		c, rec := newCtx(t, http.MethodPatch, "/api/v1/tickets/t1/mark-used", "", nil, "u1", "ticket_staff")
		c.SetParamNames("id")
		c.SetParamValues("t1")

		require.NoError(t, h.MarkTicketAsUsed(c))
		assert.Equal(t, http.StatusOK, rec.Code)
	})

	t.Run("NotFound", func(t *testing.T) {
		fake := &fakeBookingService{
			markTicketAsUsedFn: func(_ context.Context, _ string) error { return services.ErrTicketNotFound },
		}
		h := newHandlerWithFake(t, fake)

		c, rec := newCtx(t, http.MethodPatch, "/api/v1/tickets/bad/mark-used", "", nil, "u1", "ticket_staff")
		c.SetParamNames("id")
		c.SetParamValues("bad")

		require.NoError(t, h.MarkTicketAsUsed(c))
		assert.Equal(t, http.StatusNotFound, rec.Code)
	})
}
