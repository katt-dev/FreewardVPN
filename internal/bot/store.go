package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// Device is one phone or laptop. Each has its own key and link, so the owner
// can cut off a single device without touching the others.
type Device struct {
	Slot        string  `json:"slot"`
	ID          string  `json:"id"`
	Email       string  `json:"email"`
	Name        string  `json:"name"`
	SubToken    string  `json:"sub_token"`
	AddedMs     int64   `json:"added_ms"`
	FirstSeenMs int64   `json:"first_seen_ms,omitempty"`
	Phones      []Phone `json:"phones,omitempty"` // app installs seen using this key, see phones.go
}

// UserRecord is everything the bot remembers about one person.
type UserRecord struct {
	KeyID     string   `json:"key_id,omitempty"` // legacy single key, moved into Devices on load
	ExpiresMs int64    `json:"expires_ms"`       // zero with devices means lifetime
	Lang      string   `json:"lang,omitempty"`
	Username  string   `json:"username,omitempty"` // lower case, kept fresh on every contact
	Plan      string   `json:"plan,omitempty"`
	Devices   []Device `json:"devices,omitempty"`

	TrialUsed  bool  `json:"trial_used,omitempty"`
	Reminded   int   `json:"reminded,omitempty"`
	MenuMsg    int   `json:"menu_msg,omitempty"`    // the one message this chat is built on
	BotStarted *bool `json:"bot_started,omitempty"` // nil for records from before /start was tracked

	ReferredBy int64 `json:"referred_by,omitempty"` // forgotten once the reward for the first payment is settled
	RefPaid    bool  `json:"ref_paid,omitempty"`
	RefCount   int   `json:"ref_count,omitempty"`
	RefEarned  int   `json:"ref_earned,omitempty"`
	Balance    int   `json:"balance,omitempty"`

	RefFriends int `json:"ref_friends,omitempty"` // friends who actually paid
	RefLevel   int `json:"ref_level,omitempty"`   // milestones already rewarded

	RefCode string `json:"ref_code,omitempty"` // stands in for the Telegram id in shared links

	Paid    bool `json:"paid,omitempty"`     // has bought time for themselves at least once
	WaitRub bool `json:"wait_rub,omitempty"` // asked to hear when card payments work

	Vote string `json:"vote,omitempty"` // country asked for; optional

	JoinedMs int64  `json:"joined_ms,omitempty"` // first contact; unknown for people from before it was kept
	Source   string `json:"source,omitempty"`    // where the first contact came from, see sourceIn
	TgLang   string `json:"tg_lang,omitempty"`   // Telegram's own language code, like "hy"

	PausedLeftMs   int64 `json:"paused_left_ms,omitempty"`
	PausedLifetime bool  `json:"paused_lifetime,omitempty"`
	LastPauseMs    int64 `json:"last_pause_ms,omitempty"`
}

func (r UserRecord) startedBot() bool {
	if r.BotStarted != nil {
		return *r.BotStarted
	}
	return r.MenuMsg != 0
}

// Paused reports a subscription that is frozen with time left on it.
func (r UserRecord) Paused() bool { return r.PausedLeftMs > 0 }

// maxSaneExpiry is the year 2100. Early builds stored a duration in
// nanoseconds here, and such values must not be read as dates.
const maxSaneExpiry = 4102444800000

// Active reports whether the subscription works at this moment.
func (r UserRecord) Active(now time.Time) bool {
	if len(r.Devices) == 0 || r.Paused() {
		return false
	}
	return r.ExpiresMs == 0 || r.ExpiresMs > now.UnixMilli()
}

// Lifetime reports a subscription that never ends.
func (r UserRecord) Lifetime() bool {
	return len(r.Devices) > 0 && r.ExpiresMs == 0
}

// Device finds a device by its slot.
func (r UserRecord) Device(slot string) (Device, bool) {
	i := slices.IndexFunc(r.Devices, func(d Device) bool { return d.Slot == slot })
	if i < 0 {
		return Device{}, false
	}
	return r.Devices[i], true
}

// migrate moves a legacy single key into the device list and drops what
// older builds kept and this one no longer needs.
func (r *UserRecord) migrate(id int64) {
	if r.RefPaid {
		r.ReferredBy = 0
	}
	if len(r.Devices) > 0 || r.KeyID == "" {
		return
	}
	r.Devices = []Device{{
		Slot:     "d1",
		ID:       r.KeyID,
		Email:    fmt.Sprintf("tg_%d", id),
		SubToken: rand.Text(),
		// Keys from before this field existed were set up long ago.
		FirstSeenMs: 1,
	}}
	r.KeyID = ""
}

// UserStore keeps records in memory and mirrors them to one JSON file.
type UserStore struct {
	mu    sync.Mutex
	path  string
	users map[int64]UserRecord
}

// NewUserStore loads the file, or starts empty on the first run.
func NewUserStore(path string) (*UserStore, error) {
	s := &UserStore{path: path, users: make(map[int64]UserRecord)}
	if err := readJSON(path, &s.users); err != nil {
		return nil, err
	}
	for id, rec := range s.users {
		rec.migrate(id)
		s.users[id] = rec
	}
	return s, nil
}

// Get returns a private copy, safe to read after the lock is released.
func (s *UserStore) Get(id int64) (UserRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.users[id]
	rec.Devices = slices.Clone(rec.Devices)
	return rec, ok
}

// Update changes one record and saves the file as a single step. Returning an
// error from change leaves the record as it was.
func (s *UserStore) Update(id int64, change func(*UserRecord) error) (UserRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec := s.users[id]
	rec.Devices = slices.Clone(rec.Devices)
	if err := change(&rec); err != nil {
		return UserRecord{}, err
	}
	s.users[id] = rec
	return rec, writeJSON(s.path, s.users)
}

// Snapshot copies all records for background jobs.
func (s *UserStore) Snapshot() map[int64]UserRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	snapshot := maps.Clone(s.users)
	for id, rec := range snapshot {
		rec.Devices = slices.Clone(rec.Devices)
		snapshot[id] = rec
	}
	return snapshot
}

// FindRefCode finds who a shared link belongs to.
func (s *UserStore) FindRefCode(code string) (int64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, rec := range s.users {
		if rec.RefCode == code {
			return id, true
		}
	}
	return 0, false
}

// FindStartedUsername finds a named gift recipient who has started the bot.
func (s *UserStore) FindStartedUsername(name string) (int64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, rec := range s.users {
		if rec.Username == name && rec.startedBot() {
			return id, true
		}
	}
	return 0, false
}

// Delete forgets a person completely.
func (s *UserStore) Delete(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.users[id]; !ok {
		return nil
	}
	delete(s.users, id)
	return writeJSON(s.path, s.users)
}

// Len counts the people the bot knows.
func (s *UserStore) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.users)
}

// FindDevice looks a person up by the secret in their subscription link.
func (s *UserStore) FindDevice(token string) (int64, UserRecord, Device, bool) {
	if token == "" {
		return 0, UserRecord{}, Device{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, rec := range s.users {
		for _, d := range rec.Devices {
			if d.SubToken == token {
				return id, rec, d, true
			}
		}
	}
	return 0, UserRecord{}, Device{}, false
}

// readJSON fills v from a file. A missing file means a first run, not an error.
func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) || len(data) == 0 && err == nil {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return nil
}

// writeJSON replaces a file in one move, so a crash halfway through a write
// can never leave people's subscriptions in a half written file. CreateTemp
// makes the file readable only by its owner, which keeps that true on Linux.
func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
