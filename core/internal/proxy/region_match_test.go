package proxy

import (
	"testing"

	"vmdesk/internal/config"
)

func TestMatchLocaleForCountry(t *testing.T) {
	cases := map[string]string{
		"US": "en_US.UTF-8",
		"us": "en_US.UTF-8",
		"ID": "id_ID.UTF-8",
		"JP": "ja_JP.UTF-8",
		"SG": "en_SG.UTF-8",
		"GB": "en_GB.UTF-8",
		"DE": "de_DE.UTF-8",
		"TW": "zh_TW.UTF-8",
		"ZZ": "en_US.UTF-8",
		"":   "en_US.UTF-8",
	}
	for cc, want := range cases {
		if got := MatchLocaleForCountry(cc); got != want {
			t.Errorf("MatchLocaleForCountry(%q) = %q, want %q", cc, got, want)
		}
	}
}

func TestSafeIdentityValidators(t *testing.T) {
	for _, ok := range []string{"UTC", "America/New_York", "America/Argentina/Buenos_Aires", "Asia/Jakarta"} {
		if !config.IsSafeTimezone(ok) {
			t.Errorf("expected timezone %q to be valid", ok)
		}
	}
	for _, bad := range []string{"", "-H", "UTC;id", "../etc/passwd", "America/New York"} {
		if config.IsSafeTimezone(bad) {
			t.Errorf("expected timezone %q to be rejected", bad)
		}
	}

	for _, ok := range []string{"en_US.UTF-8", "id_ID.UTF-8", "ja_JP.UTF-8", "sr_RS.UTF-8@latin"} {
		if !config.IsSafeLocale(ok) {
			t.Errorf("expected locale %q to be valid", ok)
		}
	}
	for _, bad := range []string{"", "-u", "en_US.UTF-8;id", "en US", "/etc/locale"} {
		if config.IsSafeLocale(bad) {
			t.Errorf("expected locale %q to be rejected", bad)
		}
	}

	for _, ok := range []string{"", "US", "ID", "SG", "zh-TW"} {
		if !config.IsSafeRegionTag(ok) {
			t.Errorf("expected region tag %q to be valid", ok)
		}
	}
	for _, bad := range []string{"US;id", "US/CA", "THIS_REGION_TAG_IS_TOO_LONG"} {
		if config.IsSafeRegionTag(bad) {
			t.Errorf("expected region tag %q to be rejected", bad)
		}
	}
}
