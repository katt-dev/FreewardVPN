package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Config holds everything that differs between a laptop and the server.
// Secrets come from environment variables and never from source code.
type Config struct {
	Token   string
	DataDir string
	AdminID int64

	PublicURL string // https://sub.example.com:2053, empty until a domain exists
	HTTPAddr  string

	Support      string // Telegram username without the @
	LifetimeName string // what the never ending subscription is called
	ChannelURL   string
	SourceURL    string

	YooMoneyWallet string
	YooMoneySecret string

	// YooKassa (ЮKassa) takes SBP payments for the self-employed. The bot asks
	// its API to create a payment and later reads the payment back to confirm it.
	YooKassaShopID string
	YooKassaKey    string       // the shop's secret key
	ykMu           sync.RWMutex // the owner can change the two above from the bot

	PlategaMerchantID string
	PlategaSecret     string
	PlategaPublic     bool // allow checkout for customers after the owner test
	PlategaMinRub     int
	plategaMu         sync.RWMutex

	CryptoToken  string // from @CryptoBot, Crypto Pay; empty turns crypto off
	CryptoAssets string // coins people may pay with
	CryptoAPI    string
	cryptoMu     sync.RWMutex // the owner can change the two above from the bot
	ymMu         sync.RWMutex // the owner can change the YooMoney wallet and secret from the bot

	Tiers      [tierCount]TierSpec
	TrialHours int
	StarRub    float64 // how many rubles one Telegram star is worth to us

	RefPercent   int // share of the first payment credited to the referrer
	RefMaxRub    int
	RefBonusDays int // bonus for the invited friend on their first payment

	HappProviderID     string // unlocks Happ's expiry banner and theme; optional
	GroqKey            string // empty turns the support agent off
	SupportModel       string
	SupportDailyTokens int // stops the agent just under the free daily ceiling
	HeavyGB            int // a key using this much in a day alerts the owner; 0 turns it off
}

// PaymentMaxRub caps a single transaction. Our payment provider does not
// clear more than this in one payment, so checkout never offers a larger sum.
const PaymentMaxRub = 10000

// TierSpec is one row of the price table. Prices are rubles per month.
type TierSpec struct {
	Hours         int
	DurationPrice int
	Users         int
	UsersPrice    int
	ServersPrice  int
}

// defaultTiers is the table agreed for launch. Every number can be overridden
// through the environment without rebuilding.
var defaultTiers = [tierCount]TierSpec{
	LITE:  {Hours: 720, DurationPrice: 59, Users: 1, UsersPrice: 0, ServersPrice: 0},
	CORE:  {Hours: 2160, DurationPrice: 49, Users: 3, UsersPrice: 20, ServersPrice: 15},
	WARD:  {Hours: 4320, DurationPrice: 44, Users: 5, UsersPrice: 35, ServersPrice: 25},
	TOTAL: {Hours: 8640, DurationPrice: 39, Users: 10, UsersPrice: 60, ServersPrice: 40},
}

// LoadConfig reads and validates the environment.
func LoadConfig() (*Config, error) {
	c := &Config{
		Token:             os.Getenv("FREEWARD_VPN_BOT_TOKEN"),
		DataDir:           os.Getenv("FREEWARD_DATA_DIR"),
		PublicURL:         strings.TrimRight(os.Getenv("FREEWARD_PUBLIC_URL"), "/"),
		HTTPAddr:          envOr("FREEWARD_HTTP_ADDR", "127.0.0.1:8080"),
		Support:           strings.TrimPrefix(envOr("FREEWARD_SUPPORT", "FreewardVPN_Manager"), "@"),
		LifetimeName:      envOr("FREEWARD_LIFETIME_NAME", "Lifetime"),
		ChannelURL:        os.Getenv("FREEWARD_CHANNEL_URL"),
		SourceURL:         os.Getenv("FREEWARD_SOURCE_URL"),
		YooMoneyWallet:    os.Getenv("FREEWARD_YOOMONEY_WALLET"),
		YooMoneySecret:    os.Getenv("FREEWARD_YOOMONEY_SECRET"),
		YooKassaShopID:    os.Getenv("FREEWARD_YOOKASSA_SHOP_ID"),
		YooKassaKey:       os.Getenv("FREEWARD_YOOKASSA_KEY"),
		PlategaMerchantID: strings.ToLower(strings.TrimSpace(os.Getenv("FREEWARD_PLATEGA_MERCHANT_ID"))),
		PlategaSecret:     strings.TrimSpace(os.Getenv("FREEWARD_PLATEGA_SECRET")),
		PlategaPublic:     os.Getenv("FREEWARD_PLATEGA_PUBLIC") == "1",
		CryptoToken:       os.Getenv("FREEWARD_CRYPTO_TOKEN"),
		CryptoAssets:      envOr("FREEWARD_CRYPTO_ASSETS", "USDT,TON,BTC"),
		CryptoAPI:         cryptoMainAPI,
		Tiers:             defaultTiers,
		HappProviderID:    os.Getenv("FREEWARD_HAPP_PROVIDER_ID"),
		GroqKey:           os.Getenv("FREEWARD_GROQ_KEY"),
		SupportModel:      envOr("FREEWARD_SUPPORT_MODEL", "openai/gpt-oss-120b"),
	}
	if c.Token == "" || c.DataDir == "" {
		return nil, fmt.Errorf("FREEWARD_VPN_BOT_TOKEN and FREEWARD_DATA_DIR are required")
	}

	var err error
	numbers := []struct {
		name  string
		dst   *int
		value int
	}{
		{"FREEWARD_TRIAL_HOURS", &c.TrialHours, 72},
		{"FREEWARD_REF_PERCENT", &c.RefPercent, 50},
		{"FREEWARD_REF_MAX_RUB", &c.RefMaxRub, 150},
		{"FREEWARD_REF_BONUS_DAYS", &c.RefBonusDays, 7},
		{"FREEWARD_SUPPORT_DAILY_TOKENS", &c.SupportDailyTokens, 180000},
		{"FREEWARD_HEAVY_GB", &c.HeavyGB, 100},
		{"FREEWARD_PLATEGA_MIN_RUB", &c.PlategaMinRub, 1},
	}
	for _, n := range numbers {
		if *n.dst, err = envInt(n.name, n.value); err != nil {
			return nil, err
		}
	}
	for t := range tierCount {
		spec := &c.Tiers[t]
		name := t.String()
		fields := []struct {
			prefix string
			dst    *int
		}{
			{"FREEWARD_DURATION_", &spec.Hours},
			{"FREEWARD_DURATION_PRICE_", &spec.DurationPrice},
			{"FREEWARD_USERS_LIMIT_", &spec.Users},
			{"FREEWARD_USER_LIMIT_PRICE_", &spec.UsersPrice},
			{"FREEWARD_INBOUND_PRICE_", &spec.ServersPrice},
		}
		for _, f := range fields {
			if *f.dst, err = envInt(f.prefix+name, *f.dst); err != nil {
				return nil, err
			}
		}
	}

	if raw := os.Getenv("FREEWARD_ADMIN_ID"); raw != "" {
		if c.AdminID, err = strconv.ParseInt(raw, 10, 64); err != nil {
			return nil, fmt.Errorf("FREEWARD_ADMIN_ID: %w", err)
		}
	}
	if os.Getenv("FREEWARD_CRYPTO_TESTNET") == "1" {
		c.CryptoAPI = cryptoTestAPI
	}
	c.StarRub = 1.3
	if raw := os.Getenv("FREEWARD_STAR_RUB"); raw != "" {
		if c.StarRub, err = strconv.ParseFloat(raw, 64); err != nil || c.StarRub <= 0 {
			return nil, fmt.Errorf("FREEWARD_STAR_RUB must be a positive number")
		}
	}
	return c, nil
}

// CardEnabled reports whether card payments can work: they need a wallet,
// a notification secret and a public address for the provider to call.
func (c *Config) CardEnabled() bool {
	wallet, secret := c.YooMoney()
	return wallet != "" && secret != "" && c.PublicURL != ""
}

// YooMoney is the wallet that receives card payments and the secret that
// seals its notices.
func (c *Config) YooMoney() (wallet, secret string) {
	c.ymMu.RLock()
	defer c.ymMu.RUnlock()
	return c.YooMoneyWallet, c.YooMoneySecret
}

// SetYooMoney switches card payments while the bot runs. Empty turns them off.
func (c *Config) SetYooMoney(wallet, secret string) {
	c.ymMu.Lock()
	defer c.ymMu.Unlock()
	c.YooMoneyWallet, c.YooMoneySecret = wallet, secret
}

// YooKassa is the shop id and secret key that take SBP payments.
func (c *Config) YooKassa() (shopID, key string) {
	c.ykMu.RLock()
	defer c.ykMu.RUnlock()
	return c.YooKassaShopID, c.YooKassaKey
}

// SetYooKassa switches SBP payments while the bot runs. Empty turns them off.
func (c *Config) SetYooKassa(shopID, key string) {
	c.ykMu.Lock()
	defer c.ykMu.Unlock()
	c.YooKassaShopID, c.YooKassaKey = shopID, key
}

// SBPEnabled reports whether SBP through YooKassa is set up. The confirmation
// and the webhook reach the bot at the public address, so that has to exist.
func (c *Config) SBPEnabled() bool {
	shopID, key := c.YooKassa()
	return shopID != "" && key != "" && c.PublicURL != ""
}

// CryptoEnabled reports whether crypto payments can work. The bot asks
// @CryptoBot itself whether an invoice is paid, so no public address is needed.
func (c *Config) CryptoEnabled() bool {
	token, _ := c.Crypto()
	return token != ""
}

// Crypto is the @CryptoBot token and the address it belongs to.
func (c *Config) Crypto() (token, api string) {
	c.cryptoMu.RLock()
	defer c.cryptoMu.RUnlock()
	return c.CryptoToken, c.CryptoAPI
}

// SetCrypto switches crypto payments while the bot runs. An empty token
// turns them off.
func (c *Config) SetCrypto(token, api string) {
	c.cryptoMu.Lock()
	defer c.cryptoMu.Unlock()
	c.CryptoToken, c.CryptoAPI = token, api
}

// TrialDuration is how long a free trial lasts.
func (c *Config) TrialDuration() time.Duration {
	return time.Duration(c.TrialHours) * time.Hour
}

func envOr(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func envInt(name string, fallback int) (int, error) {
	raw := os.Getenv(name)
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || v < 0 {
		return 0, fmt.Errorf("%s must be a non-negative number, got %q", name, raw)
	}
	return v, nil
}
