package pairing

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInviteEnrollment(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	handler := http.NewServeMux()
	handler.Handle(inviteEndpoint, InviteHandler(dir))
	handler.HandleFunc("/device", func(w http.ResponseWriter, r *http.Request) {
		if len(r.TLS.VerifiedChains) == 0 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	srv := httptest.NewUnstartedServer(handler)
	var err error
	srv.TLS, err = ServerTLS(dir)
	if err != nil {
		t.Fatal(err)
	}
	srv.StartTLS()
	defer srv.Close()
	host := srv.Listener.Addr().String()
	invite := func(name string) string {
		t.Helper()
		s, err := Invite(dir, name, host)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	code := invite("workstation")
	if !IsInvitation(code) || IsInvitation("ordinary text") {
		t.Fatal("invitation recognition failed")
	}
	device := t.TempDir()
	addr, file, err := Redeem(context.Background(), device, code)
	if err != nil || addr != "wss://"+host+"/ws" {
		t.Fatalf("first registration: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(device, file))
	if err != nil {
		t.Fatal(err)
	}
	config, err := ClientTLS(data)
	if err != nil {
		t.Fatal(err)
	}
	check := func(cfg *tls.Config) bool {
		tr := &http.Transport{TLSClientConfig: cfg}
		defer tr.CloseIdleConnections()
		c := &http.Client{Transport: tr}
		r, err := c.Get(srv.URL + "/device")
		if err != nil {
			return false
		}
		defer r.Body.Close()
		return r.StatusCode == http.StatusNoContent
	}
	if !check(config) {
		t.Fatal("enrolled device was rejected")
	}
	if _, again, err := Redeem(context.Background(), device, code); err != nil || again != file {
		t.Fatalf("same device retry: %v", err)
	}
	if _, _, err := Redeem(context.Background(), t.TempDir(), code); err == nil {
		t.Fatal("invitation registered a second device")
	}
	if err := os.Remove(filepath.Join(dir, "devices", "workstation.crt")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Redeem(context.Background(), device, code); err == nil || check(config) {
		t.Fatal("revoked device regained access")
	}
	expired := invite("expired")
	entries, err := os.ReadDir(filepath.Join(dir, "invites"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".used") {
			continue
		}
		b, _ := json.Marshal(grant{Name: "expired", Expires: time.Now().Add(-time.Minute)})
		if err := os.WriteFile(filepath.Join(dir, "invites", entry.Name()), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := Redeem(context.Background(), t.TempDir(), expired); err == nil {
		t.Fatal("accepted expired invitation")
	}
}
