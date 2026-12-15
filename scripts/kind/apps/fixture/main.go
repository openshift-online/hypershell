// Local workload for sandbox ingress integration tests.
package main

import (
	_ "embed"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"strings"

	"golang.org/x/net/websocket"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	pb "google.golang.org/grpc/health/grpc_health_v1"
)

//go:embed demo.html
var page string

func main() {
	view, err := template.New("demo").Parse(page)
	if err != nil {
		log.Fatal(err)
	}
	g := grpc.NewServer()
	pb.RegisterHealthServer(g, health.NewServer())
	protocols := new(http.Protocols)
	protocols.SetUnencryptedHTTP2(true)
	go func() {
		log.Fatal((&http.Server{Addr: "127.0.0.1:9000", Handler: g, Protocols: protocols}).ListenAndServe())
	}()
	http.Handle("/ws", websocket.Handler(func(c *websocket.Conn) {
		defer c.Close()
		var s string
		for websocket.Message.Receive(c, &s) == nil {
			if websocket.Message.Send(c, os.Args[1]+":"+s) != nil {
				return
			}
		}
	}))
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.Header.Get("Accept"), "text/html") {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Referrer-Policy", "no-referrer")
			if err := view.Execute(w, map[string]string{"Gateway": os.Args[1], "Name": r.Header.Get("X-HyperShell-Name"), "User": r.Header.Get("X-HyperShell-User-ID"), "Email": r.Header.Get("X-HyperShell-Email")}); err != nil {
				log.Print("response interrupted")
			}
			return
		}
		fmt.Fprintf(w, "gateway=%s uid=%s profile=%s credentials=%t\n", os.Args[1], r.Header.Get("X-HyperShell-User-ID"), r.Header.Get("X-HyperShell-Name"), r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "")
	})
	log.Fatal(http.ListenAndServe("127.0.0.1:8000", nil))
}
