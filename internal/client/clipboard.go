package client

import (
	"log"
	"os"
	"strings"
	"sync"
	"time"

	goclipboard "github.com/atotto/clipboard"
	"github.com/denisuvarov/openwrt-clipboard/internal/pairing"
	"github.com/denisuvarov/openwrt-clipboard/internal/protocol"
)

// mu serializes clipboard I/O and its corresponding baseline update.
type ClipboardMonitor struct {
	mu           sync.Mutex
	lastHash     string
	initialized  bool
	lastError    error
	lastReceived time.Time
	retryWrite   *string
	onChange     func(string)
	read         func() (string, error)
	write        func(string) error
	stopChan     chan struct{}
	wg           sync.WaitGroup
	debug        bool
}

func NewClipboardMonitor(debug bool, onChange func(string)) *ClipboardMonitor {
	return &ClipboardMonitor{onChange: onChange, read: goclipboard.ReadAll,
		write: goclipboard.WriteAll, stopChan: make(chan struct{}), debug: debug}
}

func (m *ClipboardMonitor) Start() {
	m.checkClipboard()
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		tick := time.NewTicker(500 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
				m.checkClipboard()
			case <-m.stopChan:
				return
			}
		}
	}()
}

func (m *ClipboardMonitor) checkClipboard() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pollLocked()
}

func (m *ClipboardMonitor) pollLocked() {
	content, err := m.read()
	if err != nil {
		m.recordError(err)
		return
	}
	first := !m.initialized
	m.initialized = true
	var hash string
	if len(content) > 0 && len(content) <= protocol.MaxContentSize && !pairing.IsInvitation(content) && !isFilePath(content) {
		hash = protocol.ComputeHash(content)
	}
	if hash == m.lastHash && m.retryWrite != nil {
		m.writeLocked(*m.retryWrite)
		return
	}
	m.recordError(nil)
	if hash == m.lastHash {
		return
	}
	m.retryWrite = nil
	m.lastHash = hash
	if !first && hash != "" && m.onChange != nil {
		m.onChange(content)
	}
}

// Check for an offline copy made between the last poll and the handshake.
func (m *ClipboardMonitor) apply(content string, snapshot bool, hasPending func() bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if snapshot {
		m.pollLocked()
		if hasPending() {
			return
		}
	}
	m.writeLocked(content)
}

func (m *ClipboardMonitor) writeLocked(content string) {
	err := m.write(content)
	m.recordError(err)
	if err != nil {
		m.retryWrite = &content
		return
	}
	m.retryWrite = nil
	m.initialized = true
	m.lastHash = protocol.ComputeHash(content)
	m.lastReceived = time.Now()
}

func (m *ClipboardMonitor) recordError(err error) {
	if m.debug && err != nil && m.lastError == nil {
		log.Printf("Clipboard unavailable: %v", err)
	}
	m.lastError = err
}

func (m *ClipboardMonitor) Stop() {
	close(m.stopChan)
	m.wg.Wait()
}

// isFilePath проверяет является ли строка путем к файлу
func isFilePath(text string) bool {
	// Убираем пробелы по краям
	text = strings.TrimSpace(text)
	if len(text) == 0 {
		return false
	}

	// Проверяем паттерны путей
	// Unix/Mac пути начинаются с /
	if strings.HasPrefix(text, "/") {
		// Проверяем что это реальный файл
		if info, err := os.Stat(text); err == nil && !info.IsDir() {
			return true
		}
	}

	// Windows пути начинаются с C:\ или подобное
	if len(text) >= 3 && text[1] == ':' && (text[2] == '\\' || text[2] == '/') {
		if info, err := os.Stat(text); err == nil && !info.IsDir() {
			return true
		}
	}

	// file:// URI
	if strings.HasPrefix(text, "file://") {
		return true
	}

	return false
}
