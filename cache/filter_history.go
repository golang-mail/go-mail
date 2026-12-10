package cache

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// FilterHit records one filter that matched an email. Repeat matches of the
// same filter with the same actions in the same mailbox (e.g. "Run All")
// update Last and Count instead of adding a new entry.
type FilterHit struct {
	FilterID string    `json:"filterId,omitempty"`
	Filter   string    `json:"filter"`
	Mailbox  string    `json:"mailbox"`
	Actions  []string  `json:"actions"`
	First    time.Time `json:"first"`
	Last     time.Time `json:"last"`
	Count    int       `json:"count"`
}

const (
	filterHistoryMaxPerEmail = 20
	filterHistoryRetention   = 180 * 24 * time.Hour
)

// FilterHistory remembers which filters matched which emails. Entries are
// keyed by account and Message-ID so they follow an email across moves,
// where its UID changes. Emails without a Message-ID fall back to
// mailbox+UID, which a move does not survive.
type FilterHistory struct {
	mu     sync.Mutex
	path   string
	loaded bool
	dirty  bool
	// account -> email key -> hits, oldest first.
	data map[string]map[string][]FilterHit
}

// NewFilterHistory returns a history persisted at path; it loads lazily.
// An empty path keeps it in memory only.
func NewFilterHistory(path string) *FilterHistory {
	return &FilterHistory{path: path}
}

var (
	defaultFilterHistoryMu  sync.Mutex
	defaultFilterHistory    *FilterHistory
	defaultFilterHistoryDir string
)

// DefaultFilterHistory returns the process-wide history, stored under
// ConfigDir. It is rebuilt if ConfigDir changes (tests point it at temp
// dirs) and kept in memory only while ConfigDir is unset.
func DefaultFilterHistory() *FilterHistory {
	defaultFilterHistoryMu.Lock()
	defer defaultFilterHistoryMu.Unlock()
	if defaultFilterHistory == nil || defaultFilterHistoryDir != ConfigDir {
		path := ""
		if ConfigDir != "" {
			path = ConfigPath(filepath.Join("db", "filter-history.json"))
		}
		defaultFilterHistory = NewFilterHistory(path)
		defaultFilterHistoryDir = ConfigDir
	}
	return defaultFilterHistory
}

// FilterHistoryKey is the lookup key for email within mailbox.
func FilterHistoryKey(email *CachedEmail, mailbox string) string {
	if email.Envelope != nil {
		if id := strings.ToLower(strings.Trim(strings.TrimSpace(email.Envelope.MessageID), "<>")); id != "" {
			return "mid:" + id
		}
	}
	return "uid:" + mailbox + ":" + strconv.FormatUint(uint64(email.UID), 10)
}

func (h *FilterHistory) loadLocked() {
	if h.loaded {
		return
	}
	h.loaded = true
	h.data = map[string]map[string][]FilterHit{}
	if h.path == "" {
		return
	}
	raw, err := os.ReadFile(h.path)
	if err != nil {
		if !os.IsNotExist(err) {
			slog.Warn("failed to read filter history", "path", h.path, "error", err)
		}
		return
	}
	if err := json.Unmarshal(raw, &h.data); err != nil {
		slog.Warn("failed to parse filter history, starting empty", "path", h.path, "error", err)
		h.data = map[string]map[string][]FilterHit{}
	}
}

// Record notes that filter matched the email identified by key.
func (h *FilterHistory) Record(account, key, filterID, filterName, mailbox string, actions []string, at time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.loadLocked()
	byKey := h.data[account]
	if byKey == nil {
		byKey = map[string][]FilterHit{}
		h.data[account] = byKey
	}
	hits := byKey[key]
	for i := range hits {
		if hits[i].Filter == filterName && hits[i].Mailbox == mailbox && sameStrings(hits[i].Actions, actions) {
			hits[i].Last = at
			hits[i].Count++
			hits[i].FilterID = filterID
			h.dirty = true
			return
		}
	}
	hits = append(hits, FilterHit{
		FilterID: filterID,
		Filter:   filterName,
		Mailbox:  mailbox,
		Actions:  append([]string(nil), actions...),
		First:    at,
		Last:     at,
		Count:    1,
	})
	if len(hits) > filterHistoryMaxPerEmail {
		hits = hits[len(hits)-filterHistoryMaxPerEmail:]
	}
	byKey[key] = hits
	h.dirty = true
}

// Get returns a copy of the hits recorded for key, oldest first.
func (h *FilterHistory) Get(account, key string) []FilterHit {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.loadLocked()
	hits := h.data[account][key]
	out := make([]FilterHit, len(hits))
	for i, hit := range hits {
		out[i] = hit
		out[i].Actions = append([]string(nil), hit.Actions...)
	}
	return out
}

// HasAccount reports whether any email of account has recorded hits.
func (h *FilterHistory) HasAccount(account string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.loadLocked()
	return len(h.data[account]) > 0
}

// Prune drops the history of emails of account that are no longer cached
// (deleted, expunged, or their mailbox removed). Entries whose last match is
// after keepAfter survive anyway: a moved email is briefly absent until its
// destination mailbox syncs. Returns how many emails were dropped.
func (h *FilterHistory) Prune(account string, present map[string]bool, keepAfter time.Time) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.loadLocked()
	byKey := h.data[account]
	dropped := 0
	for key, hits := range byKey {
		if present[key] {
			continue
		}
		recent := false
		for _, hit := range hits {
			if hit.Last.After(keepAfter) {
				recent = true
				break
			}
		}
		if !recent {
			delete(byKey, key)
			dropped++
		}
	}
	if dropped > 0 {
		h.dirty = true
		if len(byKey) == 0 {
			delete(h.data, account)
		}
	}
	return dropped
}

// Flush writes the history if it changed, dropping emails whose last match
// is older than the retention window.
func (h *FilterHistory) Flush(now time.Time) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.dirty || h.path == "" {
		return nil
	}
	cutoff := now.Add(-filterHistoryRetention)
	for account, byKey := range h.data {
		for key, hits := range byKey {
			latest := time.Time{}
			for _, hit := range hits {
				if hit.Last.After(latest) {
					latest = hit.Last
				}
			}
			if latest.Before(cutoff) {
				delete(byKey, key)
			}
		}
		if len(byKey) == 0 {
			delete(h.data, account)
		}
	}
	raw, err := json.Marshal(h.data)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(h.path), 0o700); err != nil {
		return err
	}
	if err := WriteFileAtomic(h.path, raw, 0o600); err != nil {
		return err
	}
	h.dirty = false
	return nil
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
