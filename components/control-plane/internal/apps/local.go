package apps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"time"
)

// Only the disposable integration harness mounts this private socket. The
// production reconciler has no local policy writer. Local overrides are lost
// on restart and when the installation changes or disappears.
const socket = "/run/apps/policy.sock"

func localClient() http.Client {
	return http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", socket)
	}}}
}
func ListLocalServices(out io.Writer) error {
	client := localClient()
	resp, err := client.Get("http://localhost/services")
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("list: %s", resp.Status)
	}
	_, err = io.Copy(out, resp.Body)
	return err
}
func SetLocalAccess(host, mode, version string) error {
	client := localClient()
	resp, err := client.PostForm("http://localhost/access", url.Values{"host": {host}, "mode": {mode}, "version": {version}})
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("access update: %s", resp.Status)
	}
	return nil
}
func (c *controller) local(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" && r.URL.Path == "/services" {
		rows := make([]map[string]string, 0)
		c.mu.RLock()
		now := time.Now()
		for host, item := range c.index {
			if !now.Before(item.Until) {
				continue
			}
			access := "authenticated"
			if c.public[host] == item.Version {
				access = "public"
			}
			rows = append(rows, map[string]string{"host": host, "gateway": item.Gateway.Name, "workspace": item.Workspace, "sandbox": item.Sandbox, "name": item.Service, "version": item.Generation, "access": access})
		}
		c.mu.RUnlock()
		sort.Slice(rows, func(i, j int) bool {
			for _, key := range []string{"gateway", "workspace", "sandbox", "name", "host"} {
				if rows[i][key] != rows[j][key] {
					return rows[i][key] < rows[j][key]
				}
			}
			return false
		})
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(rows); err != nil {
			return
		}
		return
	}
	if r.Method != "POST" || r.URL.Path != "/access" {
		http.NotFound(w, r)
		return
	}
	host, mode := r.PostFormValue("host"), r.PostFormValue("mode")
	if mode != "public" && mode != "authenticated" {
		http.Error(w, "expected public or authenticated", 400)
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	current, ok := c.index[host]
	if !ok || !time.Now().Before(current.Until) {
		http.NotFound(w, r)
		return
	}
	if current.Generation != r.PostFormValue("version") {
		http.Error(w, "installation changed", http.StatusConflict)
		return
	}
	delete(c.public, host)
	if mode == "public" {
		c.public[host] = current.Version
	}
	w.WriteHeader(http.StatusNoContent)
}

func (c *controller) serveLocal(ctx context.Context) error {
	l, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	srv := http.Server{Handler: http.HandlerFunc(c.local), ReadHeaderTimeout: time.Second}
	stop := context.AfterFunc(ctx, func() { _ = srv.Close() })
	defer stop()
	err = srv.Serve(l)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
