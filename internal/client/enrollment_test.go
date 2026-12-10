package client

import (
	"bytes"
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/denisuvarov/openwrt-clipboard/internal/pairing"
)

func TestSwitchFromInvitationToImportedProfile(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{"HOME", "USERPROFILE", "APPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(name, home)
	}
	dir := t.TempDir()
	if err := pairing.Init(dir, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(pairing.InviteHandler(dir))
	var err error
	srv.TLS, err = pairing.ServerTLS(dir)
	if err != nil {
		t.Fatal(err)
	}
	srv.StartTLS()
	defer srv.Close()
	code, err := pairing.Invite(dir, "test-pc", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	var sent []string
	content := "initial"
	monitor := NewClipboardMonitor(false, func(s string) { sent = append(sent, s) })
	monitor.read = func() (string, error) { return content, nil }
	monitor.checkClipboard()
	content = code
	monitor.checkClipboard()
	content = "normal clipboard text"
	monitor.checkClipboard()
	if len(sent) != 1 || sent[0] != content {
		t.Fatal("invitation filter did not preserve ordinary clipboard updates")
	}

	addr, _, err := PairDevice(context.Background(), code)
	if err != nil {
		t.Fatal(err)
	}
	if saved, ok := LoadServerURL(); !ok || saved != addr {
		t.Fatal("paired address not persisted")
	}
	initial, err := ProfilePath()
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(initial)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := PairDevice(context.Background(), "invalid"); err == nil {
		t.Fatal("accepted invalid invitation")
	}
	current, _ := ProfilePath()
	if current != initial {
		t.Fatal("failed pairing switched profile")
	}
	file := filepath.Join(dir, "manual.clipprofile")
	if err := pairing.Issue(dir, file); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportProfile(file); err != nil {
		t.Fatal(err)
	}
	current, err = ProfilePath()
	if err != nil || filepath.Base(current) != pairing.ProfileName {
		t.Fatal("legacy profile not selected")
	}
	original, err := os.ReadFile(initial)
	if err != nil || !bytes.Equal(original, before) {
		t.Fatal("import overwrote the identity used to retry pairing")
	}
	saved, err := os.ReadFile(current)
	if err != nil || bytes.Equal(saved, original) {
		t.Fatal("imported profile not installed")
	}
}
