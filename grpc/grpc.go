// Package grpc provides a small helper for running a google.golang.org/grpc
// server alongside a zen application. It owns server construction, optional
// health/reflection registration, and graceful shutdown. Register generated
// services on Server.GRPC. Dependency direction: zen does not import this
// package.
package grpc

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"sync"
	"time"

	ggrpc "google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"
)

const (
	defaultAddr            = ":50051"
	defaultShutdownTimeout = 10 * time.Second
)

// Config configures a gRPC server.
type Config struct {
	// Addr is the TCP address to listen on. Default ":50051".
	Addr string

	// TLS enables transport security when non-nil. Nil means plaintext,
	// intended for local development only.
	TLS *tls.Config

	// Health registers the standard gRPC health service and reports SERVING
	// once the listener is up and NOT_SERVING during shutdown. Default false.
	Health bool

	// Reflection registers gRPC server reflection. Default false.
	// Keep it off in production.
	Reflection bool

	// ShutdownTimeout bounds GracefulStop before falling back to Stop.
	// Default 10s. A non-positive value uses the default.
	ShutdownTimeout time.Duration

	// MaxRecvMsgSize sets the maximum receive message size in bytes when > 0.
	// Zero keeps grpc-go's default (4 MiB).
	MaxRecvMsgSize int

	// MaxSendMsgSize sets the maximum send message size in bytes when > 0.
	// Zero keeps grpc-go's default (math.MaxInt32, unlimited).
	MaxSendMsgSize int

	// ServerOptions are appended after options derived from this config, so
	// they win on conflict. Use for interceptors, keepalive, stats handlers.
	ServerOptions []ggrpc.ServerOption
}

// Server wraps a grpc-go server with lifecycle helpers.
type Server struct {
	// GRPC is the underlying server. Register generated services on it.
	GRPC *ggrpc.Server

	// Health is the standard health server when Config.Health is true.
	// Use it to set per-service statuses.
	Health *health.Server

	addr            string
	shutdownTimeout time.Duration

	mu           sync.Mutex
	shutdown     bool
	serveStarted bool
	serveDone    chan struct{}
	serveOnce    sync.Once
	shutdownOnce sync.Once
	shutdownErr  error
}

// New creates a Server from cfg.
func New(cfg Config) *Server {
	addr := cfg.Addr
	if addr == "" {
		addr = defaultAddr
	}
	shutdownTimeout := cfg.ShutdownTimeout
	if shutdownTimeout <= 0 {
		shutdownTimeout = defaultShutdownTimeout
	}

	opts := make([]ggrpc.ServerOption, 0, 3+len(cfg.ServerOptions))
	if cfg.TLS != nil {
		opts = append(opts, ggrpc.Creds(credentials.NewTLS(cfg.TLS)))
	}
	if cfg.MaxRecvMsgSize > 0 {
		opts = append(opts, ggrpc.MaxRecvMsgSize(cfg.MaxRecvMsgSize))
	}
	if cfg.MaxSendMsgSize > 0 {
		opts = append(opts, ggrpc.MaxSendMsgSize(cfg.MaxSendMsgSize))
	}
	opts = append(opts, cfg.ServerOptions...)

	s := &Server{
		GRPC:            ggrpc.NewServer(opts...),
		addr:            addr,
		shutdownTimeout: shutdownTimeout,
		serveDone:       make(chan struct{}),
	}

	if cfg.Health {
		s.Health = health.NewServer()
		healthpb.RegisterHealthServer(s.GRPC, s.Health)
	}
	if cfg.Reflection {
		reflection.Register(s.GRPC)
	}

	return s
}

// Serve listens on cfg.Addr and blocks until Shutdown/Stop. It returns nil
// after a graceful or forced stop.
func (s *Server) Serve() error {
	s.mu.Lock()
	shutdown := s.shutdown
	s.mu.Unlock()
	if shutdown {
		return nil
	}
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return err
	}
	return s.ServeListener(ln)
}

// ServeListener serves on lis and blocks until Shutdown/Stop. It returns nil
// after a graceful or forced stop.
func (s *Server) ServeListener(lis net.Listener) error {
	s.mu.Lock()
	if s.shutdown {
		s.mu.Unlock()
		_ = lis.Close()
		return nil
	}
	s.serveStarted = true
	serveDone := s.serveDone
	if s.Health != nil {
		s.Health.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	}
	s.mu.Unlock()

	err := s.GRPC.Serve(lis)
	s.serveOnce.Do(func() { close(serveDone) })
	if err == nil || errors.Is(err, ggrpc.ErrServerStopped) {
		return nil
	}
	return err
}

// Shutdown marks health NOT_SERVING (when enabled), then GracefulStop with a
// timeout fallback to Stop. It is safe to call more than once and matches
// zen.Engine.OnShutdown's func() signature.
func (s *Server) Shutdown() {
	ctx, cancel := context.WithTimeout(context.Background(), s.shutdownTimeout)
	defer cancel()
	_ = s.ShutdownContext(ctx)
}

// ShutdownContext is like Shutdown but returns ctx.Err() when the deadline or
// cancellation forces Stop. It is safe to call more than once.
func (s *Server) ShutdownContext(ctx context.Context) error {
	s.shutdownOnce.Do(func() {
		s.mu.Lock()
		s.shutdown = true
		serveStarted := s.serveStarted
		serveDone := s.serveDone
		if s.Health != nil {
			s.Health.Shutdown()
		}
		s.mu.Unlock()

		if !serveStarted {
			close(serveDone)
			return
		}

		done := make(chan struct{})
		go func() {
			s.GRPC.GracefulStop()
			close(done)
		}()

		forced := false
		if ctx.Err() != nil {
			forced = true
		} else {
			select {
			case <-done:
			case <-ctx.Done():
				forced = true
			}
		}
		if forced {
			s.GRPC.Stop()
			<-serveDone
			s.mu.Lock()
			s.shutdownErr = ctx.Err()
			s.mu.Unlock()
			return
		}
		<-serveDone
	})

	s.mu.Lock()
	err := s.shutdownErr
	s.mu.Unlock()
	return err
}
