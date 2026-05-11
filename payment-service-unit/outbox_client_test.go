package grpc

import (
	"context"
	"errors"
	"net"
	"os"
	"strings"
	"testing"

	"payment-service/proto/pb"

	googlegrpc "google.golang.org/grpc"
)

type fakeOutboxServiceServer struct {
	pb.UnimplementedOutboxServiceServer

	createFunc func(context.Context, *pb.CreateOutboxEventRequest) (*pb.CreateOutboxEventResponse, error)
}

func (f fakeOutboxServiceServer) CreateOutboxEvent(ctx context.Context, req *pb.CreateOutboxEventRequest) (*pb.CreateOutboxEventResponse, error) {
	return f.createFunc(ctx, req)
}

func startOutboxTestServer(t *testing.T, server fakeOutboxServiceServer) string {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen for outbox test server: %v", err)
	}
	grpcServer := googlegrpc.NewServer()
	pb.RegisterOutboxServiceServer(grpcServer, server)

	go func() {
		_ = grpcServer.Serve(listener)
	}()

	t.Cleanup(func() {
		grpcServer.Stop()
		_ = listener.Close()
	})

	return listener.Addr().String()
}

// Test Case ID: P2_107
// Mục tiêu: OutboxClient.CreateOutboxEvent gửi event_type và payload JSON đúng qua gRPC.
// CheckDB: Không áp dụng vì test dùng fake gRPC server, không truy cập DB.
// Rollback: Không áp dụng vì test không ghi DB.
func TestOutboxClient_CreateOutboxEvent_ReturnsNil_WhenGrpcServerSucceeds(t *testing.T) {
	receivedEventType := ""
	receivedPayload := ""
	serverAddress := startOutboxTestServer(t, fakeOutboxServiceServer{
		createFunc: func(_ context.Context, req *pb.CreateOutboxEventRequest) (*pb.CreateOutboxEventResponse, error) {
			receivedEventType = req.EventType
			receivedPayload = req.Payload
			return &pb.CreateOutboxEventResponse{Success: true, Message: "ok", EventId: 1}, nil
		},
	})
	t.Setenv("WORKER_SERVICE_GRPC_URL", serverAddress)
	outboxClient, err := NewOutboxClient()
	if err != nil {
		t.Fatalf("failed to create outbox client: %v", err)
	}
	defer outboxClient.Close()

	err = outboxClient.CreateOutboxEvent(context.Background(), "PAYMENT_COMPLETED", map[string]interface{}{
		"payment_id": "payment-p2-107",
	})

	if err != nil {
		t.Fatalf("expected CreateOutboxEvent to succeed, got: %v", err)
	}
	if receivedEventType != "PAYMENT_COMPLETED" || !strings.Contains(receivedPayload, "payment-p2-107") {
		t.Fatalf("unexpected gRPC request eventType=%q payload=%q", receivedEventType, receivedPayload)
	}
}

// Test Case ID: P2_108
// Mục tiêu: OutboxClient.CreateOutboxEvent trả error khi gRPC server không phản hồi hoặc trả lỗi.
// CheckDB: Không áp dụng vì test dùng fake gRPC server, không truy cập DB.
// Rollback: Không áp dụng vì test không ghi DB.
func TestOutboxClient_CreateOutboxEvent_ReturnsError_WhenGrpcServerFails(t *testing.T) {
	serverAddress := startOutboxTestServer(t, fakeOutboxServiceServer{
		createFunc: func(context.Context, *pb.CreateOutboxEventRequest) (*pb.CreateOutboxEventResponse, error) {
			return nil, errors.New("worker unavailable")
		},
	})
	t.Setenv("WORKER_SERVICE_GRPC_URL", serverAddress)
	outboxClient, err := NewOutboxClient()
	if err != nil {
		t.Fatalf("failed to create outbox client: %v", err)
	}
	defer outboxClient.Close()

	err = outboxClient.CreateOutboxEvent(context.Background(), "PAYMENT_COMPLETED", map[string]interface{}{"payment_id": "payment-p2-108"})

	if err == nil {
		t.Fatal("expected gRPC error")
	}
}

// Test Case ID: P2_109
// Mục tiêu: OutboxClient.CreateOutboxEvent trả marshal error nếu eventData không serialize được và không gọi gRPC.
// CheckDB: Không áp dụng vì test chỉ kiểm tra JSON marshal trước gRPC.
// Rollback: Không áp dụng vì test không ghi DB.
func TestOutboxClient_CreateOutboxEvent_ReturnsMarshalError_WhenEventDataCannotSerialize(t *testing.T) {
	outboxClient := &OutboxClient{}

	err := outboxClient.CreateOutboxEvent(context.Background(), "PAYMENT_COMPLETED", map[string]interface{}{
		"bad": func() {},
	})

	if err == nil || !strings.Contains(err.Error(), "marshal") {
		t.Fatalf("expected marshal error, got: %v", err)
	}
}

// Test Case ID: P2_110
// Mục tiêu: OutboxClient.Close đóng connection thành công.
// CheckDB: Không áp dụng vì test chỉ đóng gRPC connection.
// Rollback: Không áp dụng vì test không ghi DB.
func TestOutboxClient_Close_ReturnsNil_WhenConnectionExists(t *testing.T) {
	serverAddress := startOutboxTestServer(t, fakeOutboxServiceServer{
		createFunc: func(context.Context, *pb.CreateOutboxEventRequest) (*pb.CreateOutboxEventResponse, error) {
			return &pb.CreateOutboxEventResponse{Success: true}, nil
		},
	})
	previousWorkerAddress := os.Getenv("WORKER_SERVICE_GRPC_URL")
	t.Cleanup(func() {
		_ = os.Setenv("WORKER_SERVICE_GRPC_URL", previousWorkerAddress)
	})
	_ = os.Setenv("WORKER_SERVICE_GRPC_URL", serverAddress)
	outboxClient, err := NewOutboxClient()
	if err != nil {
		t.Fatalf("failed to create outbox client: %v", err)
	}

	if err := outboxClient.Close(); err != nil {
		t.Fatalf("expected close to succeed, got: %v", err)
	}
}
