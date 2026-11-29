package main

import (
	"context"
	"fmt"
	"log"
	"time"
)

// reminder stages stored in UserRecord.Reminded, in the order they fire.
const (
	remindedSoon = iota + 1
	remindedTomorrow
	remindedEnded
	remindedComeBack
)

// runBackground does the quiet work that keeps people subscribed: it hides bad
// servers, confirms new connections, and reminds before a subscription ends.
func (a *App) runBackground(ctx context.Context) {
	minute := time.NewTicker(time.Minute)
	hour := time.NewTicker(time.Hour)
	payments := time.NewTicker(20 * time.Second)
	defer minute.Stop()
	defer hour.Stop()
	defer payments.Stop()
	// Ask the servers once now, so the first status or devices screen after a
	// start does not wait for them.
	go a.fleet.Health()
	go a.fleet.PresenceNow()
	go a.tellCardsWork()
	go a.watchFreshPayments(ctx)
	go a.watchPlatega(ctx)
	a.loadSupAcc()
	go a.watchAppStore(ctx)
	go a.watchOwnIPs(ctx)
	a.forgetOld(time.Now())
	for {
		select {
		case <-ctx.Done():
			return
		case <-payments.C:
			a.checkCrypto(ctx)
			a.checkYooKassa(ctx)
		case <-minute.C:
			a.probeServers()
			a.watchConnections()
			a.issueReceipts(ctx)
		case <-hour.C:
			a.remind(time.Now())
			a.retryOrders()
			a.watchHeavy(time.Now())
			a.monthReport(time.Now())
			a.forgetOld(time.Now())
			a.dailyBackup(ctx, time.Now())
		}
	}
}

func (a *App) probeServers() {
	defer a.fleet.saveScores()
	defer a.fleet.saveUptime()
	for _, s := range a.fleet.Probe() {
		if s.Panel.cfg.EntryGroup != "" {
			state := "проверка входа не проходит; альтернативный вход остаётся в конфигурации"
			if s.Up {
				state = "проверка входа снова проходит"
			}
			a.alert(fmt.Sprintf("%s: %s. Это состояние входного узла, а не удаление страны из подписки.", s.Panel.AdminTitle("ru"), state))
			continue
		}
		state := "hidden from subscriptions"
		if s.Up {
			state = "healthy again and back in subscriptions"
		}
		a.alert(fmt.Sprintf("Server %s is %s.", s.Panel.Title("ru"), state))
	}
	a.noteStatus(time.Now())
}

// watchConnections tells a person the moment their device connects. For
// someone unsure whether they set it up right, that message is the answer.
func (a *App) watchConnections() {
	online, _ := a.fleet.PresenceNow()
	if len(online) == 0 {
		return
	}
	for id, rec := range a.users.Snapshot() {
		for _, d := range rec.Devices {
			if d.FirstSeenMs != 0 || !online[d.Email] {
				continue
			}
			if err := a.markSeen(id, d.Slot); err != nil {
				log.Printf("mark seen %d: %v", id, err)
				continue
			}
			c := a.chatFor(context.Background(), id)
			a.notify(id, "connected", c.deviceName(d))
		}
	}
}

func (a *App) markSeen(id int64, slot string) error {
	_, err := a.users.Update(id, func(r *UserRecord) error {
		for i := range r.Devices {
			if r.Devices[i].Slot == slot {
				r.Devices[i].FirstSeenMs = time.Now().UnixMilli()
			}
		}
		return nil
	})
	return err
}

// nextReminder decides what, if anything, this person should hear now.
func nextReminder(rec UserRecord, now time.Time) (stage int, key string) {
	if len(rec.Devices) == 0 || rec.Lifetime() || rec.Paused() {
		return 0, ""
	}
	left := time.UnixMilli(rec.ExpiresMs).Sub(now)
	switch {
	case left < -72*time.Hour && rec.Reminded < remindedComeBack:
		return remindedComeBack, "remind_back"
	case left <= 0 && rec.Reminded < remindedEnded:
		return remindedEnded, "remind_0"
	case left > 0 && left <= 24*time.Hour && rec.Reminded < remindedTomorrow:
		return remindedTomorrow, "remind_1"
	case left > 24*time.Hour && left <= 48*time.Hour && rec.Reminded < remindedSoon:
		return remindedSoon, "remind_2"
	}
	return 0, ""
}

func (a *App) remind(now time.Time) {
	for id, rec := range a.users.Snapshot() {
		stage, key := nextReminder(rec, now)
		if stage == 0 {
			continue
		}
		if _, err := a.users.Update(id, func(r *UserRecord) error {
			r.Reminded = stage
			return nil
		}); err != nil {
			log.Printf("remind %d: %v", id, err)
			continue
		}
		c := a.chatFor(context.Background(), id)
		c.show(view{"subscription", t(c.lang, key), keyboard(row(
			styled(action(plain(c.lang, "btn_renew_now"), "renew", "refresh"), "success"),
		))})
	}
}

// forgetOld deletes what the service no longer needs: finished or abandoned
// orders and payment lines past their use.
func (a *App) forgetOld(now time.Time) {
	if err := a.orders.Prune(now); err != nil {
		log.Printf("prune orders: %v", err)
	}
	if err := a.payments.Prune(now); err != nil {
		log.Printf("prune payments: %v", err)
	}
}

// retryOrders finishes purchases that were paid while a panel was down.
func (a *App) retryOrders() {
	for _, o := range a.orders.Stuck() {
		if err := a.fulfil(o); err != nil {
			log.Printf("retry order %s: %v", o.ID, err)
		}
	}
}
