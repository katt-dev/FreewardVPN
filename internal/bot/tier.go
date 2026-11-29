package main

import (
	"fmt"
	"math"
	"strings"
)

// TierType is one level of the scale L, C, W, T. A plan picks a level
// separately for duration, device count and server count.
type TierType int

const (
	LITE TierType = iota
	CORE
	WARD
	TOTAL
	tierCount
)

const tierLetters = "LCWT"

// StoT turns a letter into its tier.
func StoT(letter string) (TierType, error) {
	if len(letter) == 1 {
		if i := strings.IndexByte(tierLetters, strings.ToUpper(letter)[0]); i >= 0 {
			return TierType(i), nil
		}
	}
	return LITE, fmt.Errorf("unknown tier %q", letter)
}

func (t TierType) String() string {
	switch t {
	case LITE:
		return "LITE"
	case CORE:
		return "CORE"
	case WARD:
		return "WARD"
	case TOTAL:
		return "TOTAL"
	default:
		return fmt.Sprintf("Tier(%d)", int(t))
	}
}

// Name is the word shown to people.
func (t TierType) Name() string {
	return [...]string{"Lite", "Core", "Ward", "Total"}[t]
}

// Letter is the single character used in plan codes.
func (t TierType) Letter() string {
	return tierLetters[t : t+1]
}

// Plan is a subscription build. Its code reads duration, devices, servers,
// so TLT means a year, one device and every server.
type Plan struct {
	Duration TierType
	Users    TierType
	Servers  TierType
}

// Code is the three letter form stored in records and button data.
func (p Plan) Code() string {
	return p.Duration.Letter() + p.Users.Letter() + p.Servers.Letter()
}

// ParsePlan reads a three letter code. Button data comes from the outside,
// so anything else is rejected.
func ParsePlan(code string) (Plan, error) {
	if len(code) != 3 {
		return Plan{}, fmt.Errorf("bad plan %q", code)
	}
	var tiers [3]TierType
	for i := range tiers {
		t, err := StoT(code[i : i+1])
		if err != nil {
			return Plan{}, err
		}
		tiers[i] = t
	}
	return Plan{tiers[0], tiers[1], tiers[2]}, nil
}

// Months is the plan length rounded to whole months, never below one.
func (c *Config) Months(p Plan) int {
	return max(1, c.Tiers[p.Duration].Hours/720)
}

// MonthlyPrice is the rubles per month for this build.
func (c *Config) MonthlyPrice(p Plan) int {
	return c.Tiers[p.Duration].DurationPrice + c.Tiers[p.Users].UsersPrice + c.Tiers[p.Servers].ServersPrice
}

// Price is the full amount for the whole period.
func (c *Config) Price(p Plan) int {
	return c.MonthlyPrice(p) * c.Months(p)
}

// rubles writes kopecks the way a Russian bank app shows them: 59,37.
func rubles(kopecks int) string {
	return fmt.Sprintf("%d,%02d", kopecks/100, kopecks%100)
}

// Stars converts rubles to Telegram stars, rounding up so we never undercharge.
func (c *Config) Stars(rub int) int {
	return max(1, int(math.Ceil(float64(rub)/c.StarRub)))
}

// RefReward is what a referrer earns from a friend's first payment. It stays
// below the payment itself, so paying from a second account never profits.
func (c *Config) RefReward(paidRub int) int {
	return min(paidRub*c.RefPercent/100, c.RefMaxRub)
}
