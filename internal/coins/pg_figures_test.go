//go:build coinsintegration

package coins

// pinAwards keeps the database tests on round award figures. They test ledger
// mechanics, so a change to the launch amounts should not move them.
func pinAwards(cfg *EconomyConfig) {
	cfg.Awards.ResourceApproved = 80
	cfg.Awards.ReferralReferrer = 60
	cfg.Referral.LifetimeCoinCap = 600
}

// pinFigures also fixes the mock test price, which the ledger tests spend at.
func pinFigures(cfg *EconomyConfig) {
	pinAwards(cfg)
	cfg.Prices.MockTest = 60
}
