package handlers

import "testing"

// Spec rows P4_044 / P4_045 describe a CancelBookingHandler at
// PATCH /bookings/:id/cancel, but the production code does not expose that
// HTTP route — booking cancellation is performed via the gRPC
// UpdateBookingStatus RPC instead. Document the spec gap here.

func TestSpec_CancelBookingHandler_NotImplemented(t *testing.T) {
	cases := []struct{ id, reason string }{
		{"P4_044_CancelBookingHandler_Success", "CancelBookingHandler is not declared on BookingHandler; cancellation goes through gRPC UpdateBookingStatus"},
		{"P4_045_CancelBookingHandler_NotOwner", "CancelBookingHandler does not exist; ownership check N/A in HTTP layer"},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) { t.Skip(c.reason) })
	}
}
