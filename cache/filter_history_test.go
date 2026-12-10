package cache

import (
	"path/filepath"
	"testing"
	"time"
)

func TestFilterHistoryRecordMergeAndPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db", "filter-history.json")
	h := NewFilterHistory(path)
	email := &CachedEmail{UID: 7, Envelope: &Envelope{MessageID: "<ABC@example.com>"}}
	key := FilterHistoryKey(email, "INBOX")
	if key != "mid:abc@example.com" {
		t.Fatalf("key = %q", key)
	}

	t0 := time.Now()
	h.Record("acc", key, "id1", "Newsletters", "INBOX", []string{"move:News"}, t0)
	h.Record("acc", key, "id1", "Newsletters", "INBOX", []string{"move:News"}, t0.Add(time.Minute))
	h.Record("acc", key, "id2", "Mark read", "News", []string{"mark_as_read"}, t0.Add(2*time.Minute))

	hits := h.Get("acc", key)
	if len(hits) != 2 {
		t.Fatalf("got %d hits, want 2: %+v", len(hits), hits)
	}
	if hits[0].Count != 2 || !hits[0].Last.Equal(t0.Add(time.Minute)) || !hits[0].First.Equal(t0) {
		t.Fatalf("repeat match not merged: %+v", hits[0])
	}

	// The moved copy has a new UID in a new mailbox but the same Message-ID.
	moved := &CachedEmail{UID: 99, Envelope: &Envelope{MessageID: "abc@example.com"}}
	if got := FilterHistoryKey(moved, "News"); got != key {
		t.Fatalf("moved email key %q != %q", got, key)
	}

	if err := h.Flush(t0); err != nil {
		t.Fatal(err)
	}
	reloaded := NewFilterHistory(path)
	if got := reloaded.Get("acc", key); len(got) != 2 || got[1].Filter != "Mark read" {
		t.Fatalf("reloaded = %+v", got)
	}
	if got := reloaded.Get("other", key); len(got) != 0 {
		t.Fatalf("history leaked across accounts: %+v", got)
	}
}

func TestFilterHistoryNoMessageIDFallsBackToUID(t *testing.T) {
	email := &CachedEmail{UID: 5}
	if got := FilterHistoryKey(email, "INBOX"); got != "uid:INBOX:5" {
		t.Fatalf("key = %q", got)
	}
}

func TestFilterHistoryCapAndRetention(t *testing.T) {
	path := filepath.Join(t.TempDir(), "h.json")
	h := NewFilterHistory(path)
	now := time.Now()
	for i := 0; i < filterHistoryMaxPerEmail+5; i++ {
		h.Record("acc", "k", "", "f"+string(rune('a'+i)), "INBOX", nil, now)
	}
	if got := len(h.Get("acc", "k")); got != filterHistoryMaxPerEmail {
		t.Fatalf("kept %d hits, want %d", got, filterHistoryMaxPerEmail)
	}

	h.Record("acc", "old", "", "f", "INBOX", nil, now.Add(-filterHistoryRetention-time.Hour))
	if err := h.Flush(now); err != nil {
		t.Fatal(err)
	}
	if got := h.Get("acc", "old"); len(got) != 0 {
		t.Fatalf("expired entry kept: %+v", got)
	}
	if got := h.Get("acc", "k"); len(got) == 0 {
		t.Fatal("recent entry dropped")
	}
}

func TestFilterHistoryPruneDeleted(t *testing.T) {
	h := NewFilterHistory("")
	now := time.Now()
	old := now.Add(-48 * time.Hour)
	h.Record("acc", "kept", "", "f", "INBOX", nil, old)
	h.Record("acc", "deleted", "", "f", "INBOX", nil, old)
	h.Record("acc", "moving", "", "f", "INBOX", nil, now)
	h.Record("other", "deleted", "", "f", "INBOX", nil, old)

	n := h.Prune("acc", map[string]bool{"kept": true}, now.Add(-24*time.Hour))
	if n != 1 {
		t.Fatalf("dropped %d, want 1", n)
	}
	if len(h.Get("acc", "deleted")) != 0 {
		t.Fatal("deleted email history kept")
	}
	if len(h.Get("acc", "kept")) == 0 || len(h.Get("acc", "moving")) == 0 {
		t.Fatal("present or recently matched email pruned")
	}
	if len(h.Get("other", "deleted")) == 0 {
		t.Fatal("prune touched another account")
	}
}
