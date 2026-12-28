package coins

import (
	"encoding/json"
	"strings"
)

const designEconomyFlag = "coin_economy_design_v1"

// ApplyDesignAmounts moves a stored economy config to the coins-page amounts,
// once. Without it a saved config would keep overriding the new defaults; keys
// the store never had already come from the defaults.
func ApplyDesignAmounts(settings SettingStore) error {
	if _, done, err := settings.GetSystemSetting(designEconomyFlag); err != nil || done {
		return err
	}
	value, found, err := settings.GetSystemSetting(EconomyConfigSettingKey)
	if err != nil {
		return err
	}
	if found && strings.TrimSpace(value) != "" {
		cfg := DefaultEconomyConfig()
		if err := json.Unmarshal([]byte(value), &cfg); err != nil {
			return err
		}
		want := DefaultEconomyConfig()
		cfg.Prices.Video, cfg.Prices.MockTest = want.Prices.Video, want.Prices.MockTest
		cfg.Awards.ProfileComplete = want.Awards.ProfileComplete
		cfg.Awards.ProfileInstalment = want.Awards.ProfileInstalment
		cfg.Awards.ProfileInstalments = want.Awards.ProfileInstalments
		cfg.Awards.ReferralReferrer = want.Awards.ReferralReferrer
		cfg.Awards.ResourceApproved = want.Awards.ResourceApproved
		cfg.Referral.LifetimeCoinCap = want.Referral.LifetimeCoinCap
		encoded, err := json.Marshal(cfg)
		if err != nil {
			return err
		}
		if err := settings.SetSystemSetting(EconomyConfigSettingKey, string(encoded)); err != nil {
			return err
		}
	}
	return settings.SetSystemSetting(designEconomyFlag, "done")
}
