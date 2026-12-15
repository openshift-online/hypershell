// Native gRPC and WebSocket smoke test. Read the transient credential on stdin.
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strings"
	"time"

	"golang.org/x/net/websocket"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	pb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
func main() {
	ca, err := os.ReadFile(os.Args[1])
	must(err)
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(ca) {
		log.Fatal("bad CA")
	}
	config := &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS13, VerifyConnection: func(s tls.ConnectionState) error {
		if s.CurveID != tls.X25519MLKEM768 {
			return fmt.Errorf("unexpected group %s", s.CurveID)
		}
		return nil
	}}
	b, err := io.ReadAll(os.Stdin)
	must(err)
	cred := "Bearer " + strings.TrimSpace(string(b))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	dial := func(ctx context.Context, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "tcp", os.Args[5])
	}
	conn, err := grpc.NewClient("passthrough:///"+os.Args[2], grpc.WithAuthority(os.Args[2]), grpc.WithContextDialer(dial), grpc.WithTransportCredentials(credentials.NewTLS(config)))
	must(err)
	defer conn.Close()
	client := pb.NewHealthClient(conn)
	_, err = client.Check(ctx, &pb.HealthCheckRequest{})
	if status.Code(err) != codes.Unauthenticated {
		log.Fatalf("expected unauthenticated, got %v", err)
	}
	fmt.Println("anonymous RPC rejected")
	ctx = metadata.AppendToOutgoingContext(ctx, "authorization", cred)
	reply, err := client.Check(ctx, &pb.HealthCheckRequest{})
	must(err)
	if reply.Status != pb.HealthCheckResponse_SERVING {
		log.Fatal("service not ready")
	}
	stream, err := client.Watch(ctx, &pb.HealthCheckRequest{})
	must(err)
	msg, err := stream.Recv()
	must(err)
	fmt.Println("authenticated unary and streaming RPC", msg.Status)
	host := os.Args[3]
	config.ServerName = host
	raw, err := dial(ctx, "")
	must(err)
	defer raw.Close()
	must(raw.SetDeadline(time.Now().Add(5 * time.Second)))
	tlsConn := tls.Client(raw, config)
	cfg, err := websocket.NewConfig("wss://"+host+"/ws", "https://"+host)
	must(err)
	cfg.Header.Set("Authorization", cred)
	ws, err := websocket.NewClient(cfg, tlsConn)
	must(err)
	defer ws.Close()
	must(websocket.Message.Send(ws, "echo"))
	var s string
	must(websocket.Message.Receive(ws, &s))
	if s != os.Args[4]+":echo" {
		log.Fatal("wrong WebSocket route")
	}
	fmt.Println("WebSocket echo passed", os.Args[4])
}
