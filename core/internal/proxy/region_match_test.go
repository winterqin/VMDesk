package proxy

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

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

func withProbeEndpoints(t *testing.T, eps []probeEndpoint) {
	t.Helper()
	old := probeEndpoints
	probeEndpoints = eps
	t.Cleanup(func() { probeEndpoints = old })
}

func TestProbeRunnerExitPrefersCountryCodeOverFullName(t *testing.T) {
	// ip-api.com 形态：country 是英文全名，countryCode 才是 ISO-2 代码
	ipapi := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"success","country":"United States","countryCode":"US","region":"CA","regionName":"California","city":"Los Angeles","isp":"Example ISP","org":"Example Org","query":"198.51.100.7","timezone":"America/Los_Angeles"}`))
	}))
	t.Cleanup(ipapi.Close)
	withProbeEndpoints(t, []probeEndpoint{{infoURL: ipapi.URL + "/json"}})

	res := ProbeRunnerExitCtx(&Runner{mode: "system"}, 3*time.Second, false)
	if !res.OK {
		t.Fatalf("expected probe ok, got error %q", res.Error)
	}
	if res.Country != "US" {
		t.Fatalf("expected ISO-2 country code US, got %q", res.Country)
	}
	if res.IP != "198.51.100.7" || res.Timezone != "America/Los_Angeles" || res.City != "Los Angeles" || res.Org != "Example Org" {
		t.Fatalf("unexpected probe fields: %+v", res)
	}
}

func TestProbeRunnerExitIpinfoShapeKeepsCountryCode(t *testing.T) {
	// ipinfo.io 形态：country 即 ISO-2 代码，且没有 countryCode 字段
	ipinfo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ip":"203.0.113.5","hostname":"example.net","city":"Tokyo","region":"Tokyo","country":"JP","org":"AS0 Example","timezone":"Asia/Tokyo"}`))
	}))
	t.Cleanup(ipinfo.Close)
	withProbeEndpoints(t, []probeEndpoint{{infoURL: ipinfo.URL + "/json"}})

	res := ProbeRunnerExitCtx(&Runner{mode: "system"}, 3*time.Second, false)
	if !res.OK || res.Country != "JP" || res.Timezone != "Asia/Tokyo" {
		t.Fatalf("unexpected ipinfo probe result: %+v", res)
	}
}

func TestProbeRunnerExitFallsBackWithinBudgetWhenPrimaryHangs(t *testing.T) {
	hang := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	t.Cleanup(hang.Close)
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"success","country":"Indonesia","countryCode":"ID","city":"Jakarta","isp":"Example ISP","query":"203.0.113.9","timezone":"Asia/Jakarta"}`))
	}))
	t.Cleanup(fallback.Close)
	withProbeEndpoints(t, []probeEndpoint{{infoURL: hang.URL + "/json"}, {infoURL: fallback.URL + "/json"}})

	start := time.Now()
	res := ProbeRunnerExitCtx(&Runner{mode: "system"}, 3*time.Second, false)
	elapsed := time.Since(start)
	if !res.OK || res.Country != "ID" || res.Timezone != "Asia/Jakarta" {
		t.Fatalf("expected fallback endpoint to answer, got %+v", res)
	}
	if elapsed > 2500*time.Millisecond {
		t.Fatalf("fallback endpoint should be tried within the first half of the budget, took %s", elapsed)
	}
}
