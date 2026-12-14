package grpc

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

func TestNewDefaults(t *testing.T) {
	srv := New(Config{})
	if srv.GRPC == nil {
		t.Fatal("nil grpc server")
	}
	if srv.Health != nil {
		t.Fatal("health should be nil by default")
	}
}

func TestServeAndShutdown_HealthServingThenNotServing(t *testing.T) {
	srv := New(Config{Health: true})
	srv.Health.SetServingStatus("greeter.v1.Greeter", grpc_health_v1.HealthCheckResponse_SERVING)

	lis := bufconn.Listen(1024 * 1024)
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ServeListener(lis) }()

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return lis.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	hc := grpc_health_v1.NewHealthClient(conn)
	resp, err := hc.Check(context.Background(), &grpc_health_v1.HealthCheckRequest{})
	if err != nil || resp.Status != grpc_health_v1.HealthCheckResponse_SERVING {
		t.Fatalf("overall: %v %v", resp, err)
	}
	resp, err = hc.Check(context.Background(), &grpc_health_v1.HealthCheckRequest{Service: "greeter.v1.Greeter"})
	if err != nil || resp.Status != grpc_health_v1.HealthCheckResponse_SERVING {
		t.Fatalf("named: %v %v", resp, err)
	}

	srv.Shutdown()
	if err := <-errCh; err != nil {
		t.Fatalf("serve returned error: %v", err)
	}

	resp, err = srv.Health.Check(context.Background(), &grpc_health_v1.HealthCheckRequest{})
	if err != nil || resp.Status != grpc_health_v1.HealthCheckResponse_NOT_SERVING {
		t.Fatalf("overall after shutdown: %v %v", resp, err)
	}
	resp, err = srv.Health.Check(context.Background(), &grpc_health_v1.HealthCheckRequest{Service: "greeter.v1.Greeter"})
	if err != nil || resp.Status != grpc_health_v1.HealthCheckResponse_NOT_SERVING {
		t.Fatalf("named after shutdown: %v %v", resp, err)
	}
}

func TestServeListener_ReturnsNilAfterStop(t *testing.T) {
	srv := New(Config{})
	lis := bufconn.Listen(1024 * 1024)
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ServeListener(lis) }()

	srv.Shutdown()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("expected nil, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("serve did not exit")
	}
}

func TestShutdownBeforeServe_DoesNotDeadlock(t *testing.T) {
	srv := New(Config{Health: true})
	done := make(chan struct{})
	go func() {
		srv.Shutdown()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown deadlocked before serve")
	}

	lis := bufconn.Listen(1024 * 1024)
	if err := srv.ServeListener(lis); err != nil {
		t.Fatalf("serve after shutdown: %v", err)
	}
}

func TestShutdownContext_CanceledForcesStop(t *testing.T) {
	srv := New(Config{})
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ServeListener(lis) }()

	// Wait until the server is accepting connections.
	deadline := time.Now().Add(2 * time.Second)
	for {
		conn, dialErr := net.DialTimeout("tcp", lis.Addr().String(), 20*time.Millisecond)
		if dialErr == nil {
			_ = conn.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("server did not start")
		}
		time.Sleep(5 * time.Millisecond)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // force Stop path
	err = srv.ShutdownContext(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("serve returned %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("serve did not exit after forced stop")
	}
}

type bytesCodec struct{}

func (bytesCodec) Marshal(v any) ([]byte, error) {
	if v == nil {
		return nil, nil
	}
	if b, ok := v.(*[]byte); ok {
		return *b, nil
	}
	if b, ok := v.([]byte); ok {
		return b, nil
	}
	return []byte{}, nil
}
func (bytesCodec) Unmarshal(data []byte, v any) error {
	if b, ok := v.(*[]byte); ok {
		*b = append((*b)[:0], data...)
	}
	return nil
}
func (bytesCodec) Name() string { return "bytes" }

func TestShutdown_IdempotentConcurrent(t *testing.T) {
	srv := New(Config{})
	lis := bufconn.Listen(1024 * 1024)
	go func() { _ = srv.ServeListener(lis) }()

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			srv.Shutdown()
		}()
	}
	wg.Wait()
}

func TestReflectionDisabledByDefault(t *testing.T) {
	srv := New(Config{})
	if _, ok := srv.GRPC.GetServiceInfo()["grpc.reflection.v1alpha.ServerReflection"]; ok {
		t.Fatal("reflection registered by default")
	}
	if _, ok := srv.GRPC.GetServiceInfo()["grpc.reflection.v1.ServerReflection"]; ok {
		t.Fatal("reflection registered by default")
	}
}

func TestReflectionEnabled(t *testing.T) {
	srv := New(Config{Reflection: true})
	_, v1alpha := srv.GRPC.GetServiceInfo()["grpc.reflection.v1alpha.ServerReflection"]
	_, v1 := srv.GRPC.GetServiceInfo()["grpc.reflection.v1.ServerReflection"]
	if !v1alpha && !v1 {
		t.Fatal("reflection not registered")
	}
}

func TestServe_BindError(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	srv := New(Config{Addr: ln.Addr().String()})
	if err := srv.Serve(); err == nil {
		t.Fatal("expected bind error")
	}
}

func TestServe_AfterShutdownReturnsNil(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	srv := New(Config{Addr: addr})
	srv.Shutdown()
	if err := srv.Serve(); err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
}

type empty struct{}

type echoIface interface {
	Echo(context.Context, *empty) (*empty, error)
}
type echoServer struct{}

func (echoServer) Echo(context.Context, *empty) (*empty, error) { return &empty{}, nil }

func TestMaxRecvMsgSize(t *testing.T) {
	srv := New(Config{MaxRecvMsgSize: 32})
	desc := &grpc.ServiceDesc{
		ServiceName: "test.Echo",
		HandlerType: (*echoIface)(nil),
		Methods: []grpc.MethodDesc{{
			MethodName: "Echo",
			Handler: func(srv any, ctx context.Context, dec func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
				in := new(empty)
				if err := dec(in); err != nil {
					return nil, err
				}
				return srv.(echoIface).Echo(ctx, in)
			},
		}},
	}
	srv.GRPC.RegisterService(desc, echoServer{})

	lis := bufconn.Listen(1024 * 1024)
	go func() { _ = srv.ServeListener(lis) }()
	defer srv.Shutdown()

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return lis.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	big := make([]byte, 128)
	var out []byte
	err = conn.Invoke(context.Background(), "/test.Echo/Echo", &big, &out, grpc.ForceCodec(bytesCodec{}))
	if status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("expected ResourceExhausted, got %v (%v)", status.Code(err), err)
	}
}
