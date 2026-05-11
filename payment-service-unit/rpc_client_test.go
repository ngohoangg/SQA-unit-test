package grpc

import (
	"context"
	"errors"
	"net"
	"testing"

	"payment-service/proto/pb"

	googlegrpc "google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type fakeAuthServiceServer struct {
	pb.UnimplementedAuthServiceServer

	validateFunc func(context.Context, *pb.ValidateRequest) (*pb.ValidateResponse, error)
}

func (f fakeAuthServiceServer) Validate(ctx context.Context, req *pb.ValidateRequest) (*pb.ValidateResponse, error) {
	return f.validateFunc(ctx, req)
}

func startAuthTestServer(t *testing.T, server fakeAuthServiceServer) string {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen for auth test server: %v", err)
	}
	grpcServer := googlegrpc.NewServer()
	pb.RegisterAuthServiceServer(grpcServer, server)

	go func() {
		_ = grpcServer.Serve(listener)
	}()

	t.Cleanup(func() {
		grpcServer.Stop()
		_ = listener.Close()
	})

	return listener.Addr().String()
}

// Test Case ID: P2_111
// Mục tiêu: AuthGrpcClient.Validate trả status, role và permissions khi JWT hợp lệ.
// CheckDB: Không áp dụng vì test dùng fake gRPC server, không truy cập DB.
// Rollback: Không áp dụng vì test không ghi DB.
func TestAuthGrpcClient_Validate_ReturnsUserClaims_WhenTokenIsValid(t *testing.T) {
	serverAddress := startAuthTestServer(t, fakeAuthServiceServer{
		validateFunc: func(_ context.Context, req *pb.ValidateRequest) (*pb.ValidateResponse, error) {
			if req.Token != "valid-token" {
				t.Fatalf("unexpected token %q", req.Token)
			}
			return &pb.ValidateResponse{
				Status:      200,
				Role:        "admin",
				Permissions: []string{"payment_process"},
			}, nil
		},
	})
	t.Setenv("AUTH_RPC", serverAddress)
	authClient, err := NewAuthGrpcClient(nil)
	if err != nil {
		t.Fatalf("failed to create auth gRPC client: %v", err)
	}

	statusCode, role, permissions, err := authClient.Validate(context.Background(), "valid-token")

	if err != nil {
		t.Fatalf("expected validate to succeed, got: %v", err)
	}
	if statusCode != 200 || role != "admin" || len(permissions) != 1 || permissions[0] != "payment_process" {
		t.Fatalf("unexpected validate result status=%d role=%q permissions=%v", statusCode, role, permissions)
	}
}

// Test Case ID: P2_112
// Mục tiêu: AuthGrpcClient.Validate trả unauthenticated/domain error khi JWT sai.
// CheckDB: Không áp dụng vì test dùng fake gRPC server, không truy cập DB.
// Rollback: Không áp dụng vì test không ghi DB.
func TestAuthGrpcClient_Validate_ReturnsError_WhenTokenIsInvalid(t *testing.T) {
	serverAddress := startAuthTestServer(t, fakeAuthServiceServer{
		validateFunc: func(context.Context, *pb.ValidateRequest) (*pb.ValidateResponse, error) {
			return nil, status.Error(codes.Unauthenticated, "invalid token")
		},
	})
	t.Setenv("AUTH_RPC", serverAddress)
	authClient, err := NewAuthGrpcClient(nil)
	if err != nil {
		t.Fatalf("failed to create auth gRPC client: %v", err)
	}

	_, _, _, err = authClient.Validate(context.Background(), "bad-token")

	if err == nil {
		t.Fatal("expected invalid token to return error")
	}
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("expected unauthenticated gRPC status, got %v", err)
	}
}

// Test Case ID: P2_113
// Mục tiêu: AuthGrpcClient.Validate trả expired/unauthenticated error khi JWT hết hạn.
// CheckDB: Không áp dụng vì test dùng fake gRPC server, không truy cập DB.
// Rollback: Không áp dụng vì test không ghi DB.
func TestAuthGrpcClient_Validate_ReturnsError_WhenTokenExpired(t *testing.T) {
	serverAddress := startAuthTestServer(t, fakeAuthServiceServer{
		validateFunc: func(context.Context, *pb.ValidateRequest) (*pb.ValidateResponse, error) {
			return nil, status.Error(codes.Unauthenticated, "token expired")
		},
	})
	t.Setenv("AUTH_RPC", serverAddress)
	authClient, err := NewAuthGrpcClient(nil)
	if err != nil {
		t.Fatalf("failed to create auth gRPC client: %v", err)
	}

	_, _, _, err = authClient.Validate(context.Background(), "expired-token")

	if err == nil {
		t.Fatal("expected expired token to return error")
	}
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("expected unauthenticated gRPC status, got %v", err)
	}
}

// Test Case ID: P2_114
// Mục tiêu: AuthGrpcClient.Validate trả lỗi hạ tầng khi auth-service gRPC không phản hồi.
// CheckDB: Không áp dụng vì test không truy cập DB.
// Rollback: Không áp dụng vì test không ghi DB.
func TestAuthGrpcClient_Validate_ReturnsError_WhenGrpcServerIsDown(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to reserve local port: %v", err)
	}
	serverAddress := listener.Addr().String()
	_ = listener.Close()
	t.Setenv("AUTH_RPC", serverAddress)
	authClient, err := NewAuthGrpcClient(nil)
	if err != nil {
		t.Fatalf("failed to create auth gRPC client: %v", err)
	}

	_, _, _, err = authClient.Validate(context.Background(), "valid-token")

	if err == nil {
		t.Fatal("expected gRPC down error")
	}
	if errors.Is(err, context.Canceled) {
		t.Fatalf("expected transport error, got context canceled: %v", err)
	}
}
