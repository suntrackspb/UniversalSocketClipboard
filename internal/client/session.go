package client

import (
	"crypto/tls"
	"fmt"
	"os"
	"time"
)

const DefaultServerURL = "wss://192.168.1.1:9090/ws"

type Session struct {
	ws   *WSClient
	clip *ClipboardMonitor
}

type Status struct {
	SecurityIssue          string
	Retrying               bool
	Connected              bool
	ClipboardError         error
	LastSent, LastReceived time.Time
}

func StartSession(url, id string, debug, skipSnapshot bool, credentials *tls.Config) *Session {
	if id == "" {
		host, _ := os.Hostname()
		id = fmt.Sprintf("%s-%d", host, os.Getpid())
	}
	ws := NewWSClient(url, id, debug, credentials)
	clip := NewClipboardMonitor(debug, ws.SendClipboard)
	ws.skipFirstSnapshot = skipSnapshot
	ws.onClipboard = func(content string, snapshot bool) {
		clip.apply(content, snapshot, ws.hasPending)
	}
	clip.Start()
	ws.Start()
	return &Session{ws: ws, clip: clip}
}

func (s *Session) Status() Status {
	s.clip.mu.Lock()
	status := Status{ClipboardError: s.clip.lastError, LastReceived: s.clip.lastReceived}
	s.clip.mu.Unlock()
	s.ws.mu.Lock()
	status.SecurityIssue = s.ws.securityIssue
	status.Retrying = s.ws.retrying
	status.Connected, status.LastSent = s.ws.connected, s.ws.lastSent
	s.ws.mu.Unlock()
	return status
}

func (s *Session) Stop() {
	s.clip.Stop()
	s.ws.Close()
}
