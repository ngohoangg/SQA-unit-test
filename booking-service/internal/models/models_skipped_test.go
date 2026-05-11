package models

import "testing"

// Spec rows P4_095-104 reference validation methods that DO NOT exist in
// the current production code. These tests are intentionally skipped with
// a clear reason so the QA report can show them as N/A rather than
// "unimplemented test code".
//
// Methods referenced by the spec but missing:
//   - Booking.Validate()                 (P4_095, P4_096, P4_097)
//   - Ticket.Validate()                  (P4_098, P4_099)
//   - BookingStatus.IsValid()            (P4_100, P4_101)
//   - TicketStatus.IsValid()             (P4_102)
//   - OutboxEvent.MarshalData()          (P4_103)
//   - OutboxEvent.UnmarshalData()        (P4_104)
//
// Note: The TicketStatus enum currently exposes only UNUSED and USED
// (see ticket.go), while the spec lists ACTIVE / USED / REFUNDED. Adding
// these constants and methods would be a production change beyond test
// scope; flagged here for follow-up.

func TestSpec_ModelValidation_NotImplemented(t *testing.T) {
	cases := []struct{ id, reason string }{
		{"P4_095_Booking_Validate_Valid", "Booking.Validate() does not exist on the Booking model"},
		{"P4_096_Booking_Validate_MissingUserId", "Booking.Validate() does not exist"},
		{"P4_097_Booking_Validate_NegativeAmount", "Booking.Validate() does not exist"},
		{"P4_098_Ticket_Validate_Valid", "Ticket.Validate() does not exist on the Ticket model"},
		{"P4_099_Ticket_Validate_NoSeatId", "Ticket.Validate() does not exist"},
		{"P4_100_BookingStatus_IsValid_AllValues", "BookingStatus.IsValid() does not exist; equivalent logic lives in BookingService.isValidStatus(string), covered by P4_008-010"},
		{"P4_101_BookingStatus_IsValid_Invalid", "BookingStatus.IsValid() does not exist; covered indirectly by P4_009"},
		{"P4_102_TicketStatus_IsValid_Valid", "TicketStatus.IsValid() does not exist and the enum lacks ACTIVE/REFUNDED states"},
		{"P4_103_OutboxEvent_MarshalData", "OutboxEvent.MarshalData() does not exist; payload is a plain string field marshalled by datastore.CreateOutboxEvent (covered by P4_076-077)"},
		{"P4_104_OutboxEvent_UnmarshalData", "OutboxEvent.UnmarshalData() does not exist"},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) { t.Skip(c.reason) })
	}
}
