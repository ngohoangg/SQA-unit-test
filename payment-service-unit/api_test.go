package rest

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"payment-service/internal/module/payment/entity"

	"github.com/gin-gonic/gin"
)

type fakePaymentBiz struct {
	createPaymentFunc         func(ctx context.Context, bookingID string, amount float64) (*entity.Payment, error)
	getPaymentByBookingIDFunc func(ctx context.Context, bookingID string) (*entity.Payment, error)
	processSePayWebhookFunc   func(ctx context.Context, webhook *entity.SePayWebhook) error
	verifyCryptoPaymentFunc   func(ctx context.Context, req *entity.CryptoVerificationRequest) error
	confirmPaymentFunc        func(ctx context.Context, paymentID string, paymentMethod entity.PaymentMethod) error

	createPaymentCalled       bool
	getPaymentCalled          bool
	processSePayWebhookCalled bool
	verifyCryptoPaymentCalled bool
	confirmPaymentCalled      bool
}

func (f *fakePaymentBiz) CreatePayment(ctx context.Context, bookingID string, amount float64) (*entity.Payment, error) {
	f.createPaymentCalled = true
	return f.createPaymentFunc(ctx, bookingID, amount)
}

func (f *fakePaymentBiz) GetPaymentByBookingId(ctx context.Context, bookingID string) (*entity.Payment, error) {
	f.getPaymentCalled = true
	return f.getPaymentByBookingIDFunc(ctx, bookingID)
}

func (f *fakePaymentBiz) ProcessSePayWebhook(ctx context.Context, webhook *entity.SePayWebhook) error {
	f.processSePayWebhookCalled = true
	return f.processSePayWebhookFunc(ctx, webhook)
}

func (f *fakePaymentBiz) VerifyCryptoPayment(ctx context.Context, req *entity.CryptoVerificationRequest) error {
	f.verifyCryptoPaymentCalled = true
	return f.verifyCryptoPaymentFunc(ctx, req)
}

func (f *fakePaymentBiz) ConfirmPayment(ctx context.Context, paymentID string, paymentMethod entity.PaymentMethod) error {
	f.confirmPaymentCalled = true
	return f.confirmPaymentFunc(ctx, paymentID, paymentMethod)
}

func newPaymentHandlerForTest(fakeBiz *fakePaymentBiz) *handler {
	return &handler{paymentBiz: fakeBiz}
}

func newPaymentRouterForTest(paymentHandler *handler) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	payments := router.Group("/api/v1/payments")
	{
		payments.POST("", paymentHandler.CreatePayment)
		payments.GET("/booking/:bookingId", paymentHandler.GetPaymentByBookingId)
		payments.POST("/webhooks/sepay", paymentHandler.SePayWebhook)
		payments.POST("/crypto/verify", paymentHandler.VerifyCryptoPayment)
		payments.PATCH("/:paymentId/confirm", paymentHandler.ConfirmPayment)
	}
	return router
}

func performPaymentRequest(router *gin.Engine, method string, path string, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	responseRecorder := httptest.NewRecorder()
	router.ServeHTTP(responseRecorder, request)
	return responseRecorder
}

func samplePendingPayment() *entity.Payment {
	return &entity.Payment{
		Id:          "payment-p2-001",
		BookingId:   "booking-p2-001",
		Amount:      100000,
		PaymentDate: time.Now(),
		Status:      entity.PaymentStatusPending,
		CreatedAt:   time.Now(),
	}
}

// Test Case ID: P2_074
// Mục tiêu: POST /api/v1/payments hợp lệ trả HTTP 200 và Payment PENDING.
// CheckDB: Không áp dụng vì REST handler dùng fake business, không ghi DB.
// Rollback: Không áp dụng vì test không ghi DB.
func TestHandler_CreatePayment_ReturnsPayment_WhenRequestIsValid(t *testing.T) {
	fakeBiz := &fakePaymentBiz{
		createPaymentFunc: func(_ context.Context, bookingID string, amount float64) (*entity.Payment, error) {
			if bookingID != "booking-p2-001" || amount != 100000 {
				t.Fatalf("unexpected create payment input bookingID=%q amount=%f", bookingID, amount)
			}
			return samplePendingPayment(), nil
		},
	}
	router := newPaymentRouterForTest(newPaymentHandlerForTest(fakeBiz))

	responseRecorder := performPaymentRequest(router, http.MethodPost, "/api/v1/payments", `{"booking_id":"booking-p2-001","amount":100000}`)

	if responseRecorder.Code != http.StatusOK {
		t.Fatalf("expected HTTP 200, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
	if !fakeBiz.createPaymentCalled || !strings.Contains(responseRecorder.Body.String(), `"success":true`) {
		t.Fatalf("expected business to be called and success response, called=%v body=%s", fakeBiz.createPaymentCalled, responseRecorder.Body.String())
	}
}

// Test Case ID: P2_075
// Mục tiêu: JSON body sai format trả HTTP 400 và không gọi business.
// CheckDB: Không áp dụng vì request bị reject trước business layer.
// Rollback: Không áp dụng vì test không ghi DB.
func TestHandler_CreatePayment_ReturnsBadRequest_WhenBodyIsInvalidJSON(t *testing.T) {
	fakeBiz := &fakePaymentBiz{}
	router := newPaymentRouterForTest(newPaymentHandlerForTest(fakeBiz))

	responseRecorder := performPaymentRequest(router, http.MethodPost, "/api/v1/payments", `{invalid json`)

	if responseRecorder.Code != http.StatusBadRequest {
		t.Fatalf("expected HTTP 400, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
	if fakeBiz.createPaymentCalled {
		t.Fatal("expected business not to be called for invalid JSON")
	}
}

// Test Case ID: P2_076
// Mục tiêu: Thiếu booking_id trả HTTP 400 validation error và không gọi business.
// CheckDB: Không áp dụng vì request bị reject trước business layer.
// Rollback: Không áp dụng vì test không ghi DB.
func TestHandler_CreatePayment_ReturnsBadRequest_WhenBookingIDIsMissing(t *testing.T) {
	fakeBiz := &fakePaymentBiz{}
	router := newPaymentRouterForTest(newPaymentHandlerForTest(fakeBiz))

	responseRecorder := performPaymentRequest(router, http.MethodPost, "/api/v1/payments", `{"amount":100}`)

	if responseRecorder.Code != http.StatusBadRequest {
		t.Fatalf("expected HTTP 400, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
	if fakeBiz.createPaymentCalled {
		t.Fatal("expected business not to be called when booking_id is missing")
	}
}

// Test Case ID: P2_077
// Mục tiêu: Business layer lỗi khi create payment được map thành HTTP 500 hoặc status domain phù hợp, không lộ chi tiết nội bộ.
// CheckDB: Không áp dụng vì REST handler dùng fake business.
// Rollback: Không áp dụng vì test không ghi DB.
func TestHandler_CreatePayment_ReturnsServerError_WhenBusinessReturnsError(t *testing.T) {
	fakeBiz := &fakePaymentBiz{
		createPaymentFunc: func(context.Context, string, float64) (*entity.Payment, error) {
			return nil, errors.New("repository is down")
		},
	}
	router := newPaymentRouterForTest(newPaymentHandlerForTest(fakeBiz))

	responseRecorder := performPaymentRequest(router, http.MethodPost, "/api/v1/payments", `{"booking_id":"booking-p2-001","amount":100000}`)

	if responseRecorder.Code != http.StatusInternalServerError {
		t.Fatalf("expected HTTP 500, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
}

// Test Case ID: P2_078
// Mục tiêu: GET /api/v1/payments/booking/:bookingId trả Payment đúng bookingId.
// CheckDB: Không áp dụng vì REST handler dùng fake business.
// Rollback: Không áp dụng vì test không ghi DB.
func TestHandler_GetPaymentByBookingID_ReturnsPayment_WhenPaymentExists(t *testing.T) {
	fakeBiz := &fakePaymentBiz{
		getPaymentByBookingIDFunc: func(_ context.Context, bookingID string) (*entity.Payment, error) {
			if bookingID != "booking-p2-001" {
				t.Fatalf("unexpected bookingID %q", bookingID)
			}
			return samplePendingPayment(), nil
		},
	}
	router := newPaymentRouterForTest(newPaymentHandlerForTest(fakeBiz))

	responseRecorder := performPaymentRequest(router, http.MethodGet, "/api/v1/payments/booking/booking-p2-001", "")

	if responseRecorder.Code != http.StatusOK {
		t.Fatalf("expected HTTP 200, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
	if !fakeBiz.getPaymentCalled {
		t.Fatal("expected business GetPaymentByBookingId to be called")
	}
}

// Test Case ID: P2_079
// Mục tiêu: bookingId rỗng/whitespace bị reject HTTP 400 trước khi gọi business.
// CheckDB: Không áp dụng vì request bị reject trước business layer.
// Rollback: Không áp dụng vì test không ghi DB.
func TestHandler_GetPaymentByBookingID_ReturnsBadRequest_WhenBookingIDParamIsEmpty(t *testing.T) {
	fakeBiz := &fakePaymentBiz{}
	paymentHandler := newPaymentHandlerForTest(fakeBiz)
	gin.SetMode(gin.TestMode)
	responseRecorder := httptest.NewRecorder()
	contextUnderTest, _ := gin.CreateTestContext(responseRecorder)
	contextUnderTest.Request = httptest.NewRequest(http.MethodGet, "/api/v1/payments/booking/", nil)

	paymentHandler.GetPaymentByBookingId(contextUnderTest)

	if responseRecorder.Code != http.StatusBadRequest {
		t.Fatalf("expected HTTP 400, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
	if fakeBiz.getPaymentCalled {
		t.Fatal("expected business not to be called for empty bookingId")
	}
}

// Test Case ID: P2_080
// Mục tiêu: Payment không tồn tại được map thành HTTP 404.
// CheckDB: Không áp dụng vì REST handler dùng fake business.
// Rollback: Không áp dụng vì test không ghi DB.
func TestHandler_GetPaymentByBookingID_ReturnsNotFound_WhenPaymentDoesNotExist(t *testing.T) {
	fakeBiz := &fakePaymentBiz{
		getPaymentByBookingIDFunc: func(context.Context, string) (*entity.Payment, error) {
			return nil, errors.New("payment not found")
		},
	}
	router := newPaymentRouterForTest(newPaymentHandlerForTest(fakeBiz))

	responseRecorder := performPaymentRequest(router, http.MethodGet, "/api/v1/payments/booking/missing-booking", "")

	if responseRecorder.Code != http.StatusNotFound {
		t.Fatalf("expected HTTP 404, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
}

// Test Case ID: P2_081
// Mục tiêu: SePay webhook hợp lệ trả HTTP 200 ACK và gọi business xử lý webhook.
// CheckDB: Không áp dụng vì REST handler dùng fake business.
// Rollback: Không áp dụng vì test không ghi DB.
func TestHandler_SePayWebhook_ReturnsOK_WhenWebhookIsValid(t *testing.T) {
	fakeBiz := &fakePaymentBiz{
		processSePayWebhookFunc: func(_ context.Context, webhook *entity.SePayWebhook) error {
			if webhook.Id != 123 || webhook.TransferAmount != 100000 {
				t.Fatalf("unexpected webhook payload: %+v", webhook)
			}
			return nil
		},
	}
	router := newPaymentRouterForTest(newPaymentHandlerForTest(fakeBiz))
	body := `{"id":123,"gateway":"VCB","transactionDate":"2026-05-08","accountNumber":"123","content":"QHABCDEF1234567890ABCDEF1234567890","transferType":"in","transferAmount":100000,"accumulated":100000,"referenceCode":"ref","description":"booking"}`

	responseRecorder := performPaymentRequest(router, http.MethodPost, "/api/v1/payments/webhooks/sepay", body)

	if responseRecorder.Code != http.StatusOK {
		t.Fatalf("expected HTTP 200, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
	if !fakeBiz.processSePayWebhookCalled {
		t.Fatal("expected ProcessSePayWebhook to be called")
	}
}

// Test Case ID: P2_082
// Mục tiêu: SePay webhook thiếu field bắt buộc trả HTTP 400 và không gọi business.
// CheckDB: Không áp dụng vì request bị reject trước business layer.
// Rollback: Không áp dụng vì test không ghi DB.
func TestHandler_SePayWebhook_ReturnsBadRequest_WhenWebhookPayloadIsInvalid(t *testing.T) {
	fakeBiz := &fakePaymentBiz{}
	router := newPaymentRouterForTest(newPaymentHandlerForTest(fakeBiz))

	responseRecorder := performPaymentRequest(router, http.MethodPost, "/api/v1/payments/webhooks/sepay", `{}`)

	if responseRecorder.Code != http.StatusBadRequest {
		t.Fatalf("expected HTTP 400, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
	if fakeBiz.processSePayWebhookCalled {
		t.Fatal("expected business not to be called for invalid webhook")
	}
}

// Test Case ID: P2_083
// Mục tiêu: Webhook không match payment vẫn ACK HTTP 200 để tránh retry vô hạn, không update payment/outbox ở business.
// CheckDB: Không áp dụng vì REST handler dùng fake business.
// Rollback: Không áp dụng vì test không ghi DB.
func TestHandler_SePayWebhook_ReturnsOKAck_WhenPaymentReferenceIsNotFound(t *testing.T) {
	fakeBiz := &fakePaymentBiz{
		processSePayWebhookFunc: func(context.Context, *entity.SePayWebhook) error {
			return errors.New("payment not found")
		},
	}
	router := newPaymentRouterForTest(newPaymentHandlerForTest(fakeBiz))
	body := `{"id":123,"gateway":"VCB","transactionDate":"2026-05-08","accountNumber":"123","content":"unknown","transferType":"in","transferAmount":100000,"accumulated":100000,"referenceCode":"ref","description":"unknown"}`

	responseRecorder := performPaymentRequest(router, http.MethodPost, "/api/v1/payments/webhooks/sepay", body)

	if responseRecorder.Code != http.StatusOK {
		t.Fatalf("expected webhook ACK HTTP 200, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
}

// Test Case ID: P2_084
// Mục tiêu: Crypto payment verify hợp lệ trả HTTP 200 và gọi business verify.
// CheckDB: Không áp dụng vì REST handler dùng fake business.
// Rollback: Không áp dụng vì test không ghi DB.
func TestHandler_VerifyCryptoPayment_ReturnsOK_WhenRequestIsValid(t *testing.T) {
	fakeBiz := &fakePaymentBiz{
		verifyCryptoPaymentFunc: func(_ context.Context, req *entity.CryptoVerificationRequest) error {
			if req.BookingId != "booking-p2-001" || req.TxHash == "" {
				t.Fatalf("unexpected crypto request: %+v", req)
			}
			return nil
		},
	}
	router := newPaymentRouterForTest(newPaymentHandlerForTest(fakeBiz))
	body := `{"booking_id":"booking-p2-001","tx_hash":"0xabc","from_address":"0xfrom","to_address":"0xto","amount_eth":"0.1","amount_vnd":100000,"network":"sepolia"}`

	responseRecorder := performPaymentRequest(router, http.MethodPost, "/api/v1/payments/crypto/verify", body)

	if responseRecorder.Code != http.StatusOK {
		t.Fatalf("expected HTTP 200, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
	if !fakeBiz.verifyCryptoPaymentCalled {
		t.Fatal("expected VerifyCryptoPayment to be called")
	}
}

// Test Case ID: P2_085
// Mục tiêu: Crypto payment verify thiếu field bắt buộc trả HTTP 400 và không gọi business.
// CheckDB: Không áp dụng vì request bị reject trước business layer.
// Rollback: Không áp dụng vì test không ghi DB.
func TestHandler_VerifyCryptoPayment_ReturnsBadRequest_WhenRequestBodyIsInvalid(t *testing.T) {
	fakeBiz := &fakePaymentBiz{}
	router := newPaymentRouterForTest(newPaymentHandlerForTest(fakeBiz))

	responseRecorder := performPaymentRequest(router, http.MethodPost, "/api/v1/payments/crypto/verify", `{}`)

	if responseRecorder.Code != http.StatusBadRequest {
		t.Fatalf("expected HTTP 400, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
	if fakeBiz.verifyCryptoPaymentCalled {
		t.Fatal("expected business not to be called for invalid crypto request")
	}
}

// Test Case ID: P2_086
// Mục tiêu: Crypto verification/domain failure được map thành HTTP 400, không phải lỗi success.
// CheckDB: Không áp dụng vì REST handler dùng fake business.
// Rollback: Không áp dụng vì test không ghi DB.
func TestHandler_VerifyCryptoPayment_ReturnsBadRequest_WhenTransactionVerificationFails(t *testing.T) {
	fakeBiz := &fakePaymentBiz{
		verifyCryptoPaymentFunc: func(context.Context, *entity.CryptoVerificationRequest) error {
			return errors.New("amount mismatch")
		},
	}
	router := newPaymentRouterForTest(newPaymentHandlerForTest(fakeBiz))
	body := `{"booking_id":"booking-p2-001","tx_hash":"0xabc","from_address":"0xfrom","to_address":"0xto","amount_eth":"0.1","amount_vnd":100000,"network":"sepolia"}`

	responseRecorder := performPaymentRequest(router, http.MethodPost, "/api/v1/payments/crypto/verify", body)

	if responseRecorder.Code != http.StatusBadRequest {
		t.Fatalf("expected HTTP 400 for verification failure, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
}

// Test Case ID: P2_087
// Mục tiêu: PATCH /api/v1/payments/:paymentId/confirm hợp lệ trả HTTP 200 và gọi business confirm.
// CheckDB: Không áp dụng vì REST handler dùng fake business.
// Rollback: Không áp dụng vì test không ghi DB.
func TestHandler_ConfirmPayment_ReturnsOK_WhenPaymentMethodIsValid(t *testing.T) {
	fakeBiz := &fakePaymentBiz{
		confirmPaymentFunc: func(_ context.Context, paymentID string, paymentMethod entity.PaymentMethod) error {
			if paymentID != "payment-p2-001" || paymentMethod != entity.PaymentMethodCash {
				t.Fatalf("unexpected confirm input paymentID=%q method=%q", paymentID, paymentMethod)
			}
			return nil
		},
	}
	router := newPaymentRouterForTest(newPaymentHandlerForTest(fakeBiz))

	responseRecorder := performPaymentRequest(router, http.MethodPatch, "/api/v1/payments/payment-p2-001/confirm", `{"payment_method":"CASH"}`)

	if responseRecorder.Code != http.StatusOK {
		t.Fatalf("expected HTTP 200, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
	if !fakeBiz.confirmPaymentCalled {
		t.Fatal("expected ConfirmPayment to be called")
	}
}

// Test Case ID: P2_088
// Mục tiêu: Confirm payment với paymentId không tồn tại được map thành HTTP 404.
// CheckDB: Không áp dụng vì REST handler dùng fake business.
// Rollback: Không áp dụng vì test không ghi DB.
func TestHandler_ConfirmPayment_ReturnsNotFound_WhenPaymentDoesNotExist(t *testing.T) {
	fakeBiz := &fakePaymentBiz{
		confirmPaymentFunc: func(context.Context, string, entity.PaymentMethod) error {
			return errors.New("payment not found")
		},
	}
	router := newPaymentRouterForTest(newPaymentHandlerForTest(fakeBiz))

	responseRecorder := performPaymentRequest(router, http.MethodPatch, "/api/v1/payments/missing-payment/confirm", `{"payment_method":"CASH"}`)

	if responseRecorder.Code != http.StatusNotFound {
		t.Fatalf("expected HTTP 404, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
}

// Test Case ID: P2_089
// Mục tiêu: Confirm payment với payment_method không hợp lệ trả HTTP 400 và không gọi business.
// CheckDB: Không áp dụng vì request bị reject trước business layer.
// Rollback: Không áp dụng vì test không ghi DB.
func TestHandler_ConfirmPayment_ReturnsBadRequest_WhenPaymentMethodIsInvalid(t *testing.T) {
	fakeBiz := &fakePaymentBiz{}
	router := newPaymentRouterForTest(newPaymentHandlerForTest(fakeBiz))

	responseRecorder := performPaymentRequest(router, http.MethodPatch, "/api/v1/payments/payment-p2-001/confirm", `{"payment_method":"UNKNOWN"}`)

	if responseRecorder.Code != http.StatusBadRequest {
		t.Fatalf("expected HTTP 400, got %d body=%s", responseRecorder.Code, responseRecorder.Body.String())
	}
	if fakeBiz.confirmPaymentCalled {
		t.Fatal("expected business not to be called for invalid payment method")
	}
}
