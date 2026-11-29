package main

import (
	"crypto/rand"
	"maps"
	"slices"
	"sync"
	"time"
)

// Payment is one line of the books. It is written before anything else
// happens, so one charge can never be counted twice. It says nothing about who
// paid: the order that knew it is deleted soon after it is done.
type Payment struct {
	ChargeID string `json:"charge_id"`
	Rub      int    `json:"rub"`
	Stars    int    `json:"stars,omitempty"`
	AtMs     int64  `json:"at_ms"`
}

// paymentsKept is how long a payment line stays: long enough that a payment
// service repeating its notice finds it, short enough to be no history.
const paymentsKept = 30 * 24 * time.Hour

// PaymentStore is the list of recently received payments.
type PaymentStore struct {
	mu   sync.Mutex
	path string
	list []Payment
}

// NewPaymentStore loads payments.json.
func NewPaymentStore(path string) (*PaymentStore, error) {
	s := &PaymentStore{path: path}
	if err := readJSON(path, &s.list); err != nil {
		return nil, err
	}
	// Older builds also stored who paid; writing at once removes that.
	return s, s.Prune(time.Now())
}

// Prune drops payments older than paymentsKept.
func (s *PaymentStore) Prune(now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	oldest := now.Add(-paymentsKept).UnixMilli()
	s.list = slices.DeleteFunc(s.list, func(p Payment) bool { return p.AtMs < oldest })
	if len(s.list) == 0 {
		s.list = nil
	}
	return writeJSON(s.path, s.list)
}

// AddIfNew records a payment and reports false for a repeat, which is how one
// charge can never extend a subscription twice.
func (s *PaymentStore) AddIfNew(p Payment) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.ContainsFunc(s.list, func(old Payment) bool { return old.ChargeID == p.ChargeID }) {
		return false, nil
	}
	s.list = append(s.list, p)
	if err := writeJSON(s.path, s.list); err != nil {
		s.list = s.list[:len(s.list)-1]
		return false, err
	}
	return true, nil
}

// Has reports whether a charge is already in the books.
func (s *PaymentStore) Has(chargeID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.list, func(p Payment) bool { return p.ChargeID == chargeID })
}

// Total sums the rubles of the kept payments for the owner's statistics.
func (s *PaymentStore) Total() (count, rub int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.list {
		rub += p.Rub
	}
	return len(s.list), rub
}

// Order is a purchase the bot prepared. The price lives here on the server;
// nothing a client sends can change it.
type Order struct {
	ID         string `json:"id"`
	UserID     int64  `json:"user_id"`
	Plan       string `json:"plan"`
	Gift       bool   `json:"gift,omitempty"`
	GiftFor    string `json:"gift_for,omitempty"` // lower case username; empty means a link for anyone
	PriceRub   int    `json:"price_rub"`
	BalanceRub int    `json:"balance_rub,omitempty"`
	DueRub     int    `json:"due_rub"`
	Stars      int    `json:"stars,omitempty"`
	CreatedMs  int64  `json:"created_ms"`
	Via        string `json:"via,omitempty"` // the outside payment service, if any
	Ref        string `json:"ref,omitempty"` // that service's number for this order
	PaidMs     int64  `json:"paid_ms,omitempty"`
	DoneMs     int64  `json:"done_ms,omitempty"`
}

// How long orders stay. A finished order is kept a day, for the payment
// service's late repeats and for the owner to look at; one nobody paid goes
// after two days, which outlives every payment link the bot makes.
const (
	orderDoneKept   = 24 * time.Hour
	orderUnpaidKept = 48 * time.Hour
)

// OrderStore keeps orders until they are fulfilled, and briefly after.
type OrderStore struct {
	mu     sync.Mutex
	path   string
	orders map[string]Order
}

// NewOrderStore loads orders.json.
func NewOrderStore(path string) (*OrderStore, error) {
	s := &OrderStore{path: path, orders: make(map[string]Order)}
	return s, readJSON(path, &s.orders)
}

// Put saves an order.
func (s *OrderStore) Put(o Order) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	previous, exists := s.orders[o.ID]
	s.orders[o.ID] = o
	if err := writeJSON(s.path, s.orders); err != nil {
		if exists {
			s.orders[o.ID] = previous
		} else {
			delete(s.orders, o.ID)
		}
		return err
	}
	return nil
}

// Get finds an order by its id.
func (s *OrderStore) Get(id string) (Order, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orders[id]
	return o, ok
}

// Prune deletes orders that are finished or were never paid. Paid orders not
// yet delivered and transfers still waiting for the owner always stay.
func (s *OrderStore) Prune(now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	nowMs := now.UnixMilli()
	before := len(s.orders)
	maps.DeleteFunc(s.orders, func(_ string, o Order) bool {
		switch {
		case o.DoneMs != 0:
			return nowMs-o.DoneMs > orderDoneKept.Milliseconds()
		case o.PaidMs != 0:
			return false
		}
		return nowMs-o.CreatedMs > orderUnpaidKept.Milliseconds()
	})
	if len(s.orders) == before {
		return nil
	}
	return writeJSON(s.path, s.orders)
}

// DropUnpaid deletes a person's orders that no money is attached to.
func (s *OrderStore) DropUnpaid(userID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := len(s.orders)
	maps.DeleteFunc(s.orders, func(_ string, o Order) bool {
		return o.UserID == userID && o.PaidMs == 0
	})
	if len(s.orders) == before {
		return nil
	}
	return writeJSON(s.path, s.orders)
}

// Stuck lists orders that were paid but not delivered, for a later retry.
func (s *OrderStore) Stuck() []Order {
	s.mu.Lock()
	defer s.mu.Unlock()
	var stuck []Order
	for _, o := range s.orders {
		if o.PaidMs != 0 && o.DoneMs == 0 {
			stuck = append(stuck, o)
		}
	}
	return stuck
}

// Waiting lists unpaid orders sent to one payment service after a moment, so
// the bot can ask that service about them.
// Filter returns the orders that pass the test.
func (s *OrderStore) Filter(keep func(Order) bool) []Order {
	s.mu.Lock()
	defer s.mu.Unlock()
	var found []Order
	for _, o := range s.orders {
		if keep(o) {
			found = append(found, o)
		}
	}
	return found
}

func (s *OrderStore) Waiting(via string, sinceMs int64) []Order {
	s.mu.Lock()
	defer s.mu.Unlock()
	var waiting []Order
	for _, o := range s.orders {
		if o.Via == via && o.Ref != "" && o.PaidMs == 0 && o.CreatedMs >= sinceMs {
			waiting = append(waiting, o)
		}
	}
	return waiting
}

// Gift is a one time link. Lifetime gifts come only from the owner.
type Gift struct {
	Plan     string `json:"plan"`
	Lifetime bool   `json:"lifetime,omitempty"`
	For      string `json:"for,omitempty"`  // lower case username; empty means anyone
	Days     int    `json:"days,omitempty"` // days passed on by a friend, instead of a whole plan
}

// GiftStore holds unused gift codes.
type GiftStore struct {
	mu    sync.Mutex
	path  string
	gifts map[string]Gift
}

// NewGiftStore loads gifts.json.
func NewGiftStore(path string) (*GiftStore, error) {
	s := &GiftStore{path: path, gifts: make(map[string]Gift)}
	return s, readJSON(path, &s.gifts)
}

// Create stores a gift under a code nobody can guess.
func (s *GiftStore) Create(g Gift) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	code := rand.Text()
	s.gifts[code] = g
	return code, writeJSON(s.path, s.gifts)
}

// Take removes a gift and returns it, so two people opening the same link at
// the same moment cannot both get it. A gift meant for someone stays in place
// when anyone else tries it.
func (s *GiftStore) Take(code, username string) (Gift, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, ok := s.gifts[code]
	if !ok {
		return Gift{}, errGiftUsed
	}
	if g.For != "" && g.For != username {
		return Gift{}, errGiftForOther
	}
	delete(s.gifts, code)
	return g, writeJSON(s.path, s.gifts)
}

// WaitingFor finds a gift set aside for this username.
func (s *GiftStore) WaitingFor(username string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if username == "" {
		return "", false
	}
	for code, g := range s.gifts {
		if g.For == username {
			return code, true
		}
	}
	return "", false
}

// Restore puts a gift back when delivery failed, so the link keeps working.
func (s *GiftStore) Restore(code string, g Gift) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gifts[code] = g
	return writeJSON(s.path, s.gifts)
}
