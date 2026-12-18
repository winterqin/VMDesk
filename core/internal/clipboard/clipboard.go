package clipboard

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

// Entry 表示某台 VM 当前最新的剪贴板文本快照。
type Entry struct {
	Text      string `json:"text"`
	Source    string `json:"source"` // host | guest
	Seq       uint64 `json:"seq"`
	UpdatedAt string `json:"updated_at"`
}

type vmClipState struct {
	token string
	entry Entry
}

// Broker 按 VM 严格隔离剪贴板状态，绝不跨 VM 共享。
type Broker struct {
	mu     sync.RWMutex
	states map[string]*vmClipState
}

func NewBroker() *Broker {
	return &Broker{
		states: map[string]*vmClipState{},
	}
}

func (b *Broker) EnsureToken(vmName string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if st, ok := b.states[vmName]; ok && st.token != "" {
		return st.token
	}
	var raw [16]byte
	_, _ = rand.Read(raw[:])
	tok := hex.EncodeToString(raw[:])
	b.states[vmName] = &vmClipState{token: tok}
	return tok
}

func (b *Broker) ValidateToken(vmName, token string) bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	st, ok := b.states[vmName]
	return ok && st.token != "" && st.token == token
}

func (b *Broker) Set(vmName, mode, source, text string) (Entry, bool) {
	if mode == "off" {
		return Entry{}, false
	}
	if mode == "host-to-guest" && source == "guest" {
		return Entry{}, false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	st, ok := b.states[vmName]
	if !ok {
		st = &vmClipState{}
		b.states[vmName] = st
	}
	if st.entry.Text == text {
		return st.entry, true
	}
	st.entry = Entry{
		Text:      text,
		Source:    source,
		Seq:       st.entry.Seq + 1,
		UpdatedAt: time.Now().Format(time.RFC3339),
	}
	return st.entry, true
}

func (b *Broker) Get(vmName, mode string) Entry {
	if mode == "off" {
		return Entry{}
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	st, ok := b.states[vmName]
	if !ok {
		return Entry{}
	}
	return st.entry
}
