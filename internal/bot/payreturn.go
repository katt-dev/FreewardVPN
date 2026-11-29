package main

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"
)

// After paying in the bank app people come back to the chat and want to see,
// at once, that the money arrived. Waiting in silence feels like being cheated.
// So the payment page sends them back through t.me/<bot>?start=paid_<order>:
// the bot asks the payment service that very moment and shows the answer.
// YooKassa's notice is the instant path; for SBP the bot also asks about fresh
// payments every few seconds, in case a notice is late or lost.

// paidLink is where a payment page sends the person afterwards.
func (a *App) paidLink(o Order) string {
	return fmt.Sprintf("https://t.me/%s?start=paid_%s", a.username, o.ID)
}

// checkPaid answers the return from a payment page, or the "check again"
// button. Only the person's own orders are looked at.
func (c *chat) checkPaid(orderID string) {
	o, ok := c.a.orders.Get(orderID)
	if !ok || o.UserID != c.id {
		c.show(c.mainView())
		return
	}
	if o.PaidMs == 0 && o.Ref != "" {
		switch o.Via {
		case "sbp":
			c.a.yooKassaCheck(c.ctx, o.Ref)
		case "platega":
			if err := c.a.plategaCheck(c.ctx, o); err != nil {
				log.Printf("platega return order %s: %v", o.ID, err)
			}
		}
		o, _ = c.a.orders.Get(orderID)
	}
	if o.PaidMs != 0 {
		rec, _ := c.a.users.Get(c.id)
		c.show(view{"main", t(c.lang, "pay_done", c.a.expiryText(rec, c.lang)), keyboard(
			row(action(plain(c.lang, "btn_menu"), "menu", "home")),
		)})
		return
	}
	c.show(view{"checkout", t(c.lang, "pay_waiting"), keyboard(
		row(styled(action(plain(c.lang, "btn_pay_check"), "paid:"+o.ID, "refresh"), "success")),
		row(c.back("menu")),
	)})
}

// paidArg reads "paid_<order>" from a /start.
func paidArg(arg string) (string, bool) {
	return strings.CutPrefix(arg, "paid_")
}

const (
	freshPaymentEvery = 3 * time.Second
	freshPaymentFor   = 15 * time.Minute
)

// watchFreshPayments asks YooKassa about SBP payments opened in the last few
// minutes. It runs apart from the other jobs, so a slow answer holds up nothing.
func (a *App) watchFreshPayments(ctx context.Context) {
	tick := time.NewTicker(freshPaymentEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if !a.cfg.SBPEnabled() {
				continue
			}
			since := time.Now().Add(-freshPaymentFor).UnixMilli()
			for _, o := range a.orders.Waiting("sbp", since) {
				a.yooKassaCheck(ctx, o.Ref)
			}
		}
	}
}
