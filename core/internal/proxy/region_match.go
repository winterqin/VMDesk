package proxy

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"vmdesk/internal/config"
)

var countryLocaleMap = map[string]string{
	"US": "en_US.UTF-8",
	"GB": "en_GB.UTF-8",
	"UK": "en_GB.UTF-8",
	"CA": "en_CA.UTF-8",
	"AU": "en_AU.UTF-8",
	"NZ": "en_NZ.UTF-8",
	"SG": "en_SG.UTF-8",
	"IE": "en_IE.UTF-8",
	"PH": "en_PH.UTF-8",
	"IN": "en_IN.UTF-8",
	"ID": "id_ID.UTF-8",
	"MY": "ms_MY.UTF-8",
	"TH": "th_TH.UTF-8",
	"VN": "vi_VN.UTF-8",
	"JP": "ja_JP.UTF-8",
	"KR": "ko_KR.UTF-8",
	"TW": "zh_TW.UTF-8",
	"HK": "zh_HK.UTF-8",
	"CN": "zh_CN.UTF-8",
	"DE": "de_DE.UTF-8",
	"AT": "de_AT.UTF-8",
	"CH": "de_CH.UTF-8",
	"FR": "fr_FR.UTF-8",
	"NL": "nl_NL.UTF-8",
	"ES": "es_ES.UTF-8",
	"MX": "es_MX.UTF-8",
	"IT": "it_IT.UTF-8",
	"PT": "pt_PT.UTF-8",
	"BR": "pt_BR.UTF-8",
	"RU": "ru_RU.UTF-8",
	"PL": "pl_PL.UTF-8",
	"SE": "sv_SE.UTF-8",
	"NO": "nb_NO.UTF-8",
	"DK": "da_DK.UTF-8",
	"FI": "fi_FI.UTF-8",
	"TR": "tr_TR.UTF-8",
	"AE": "ar_AE.UTF-8",
	"SA": "ar_SA.UTF-8",
}

// MatchLocaleForCountry 根据出口 IP 所属国家/地区 ISO-2 代码匹配对应的 Ubuntu UTF-8 Locale。
func MatchLocaleForCountry(countryCode string) string {
	cc := strings.ToUpper(strings.TrimSpace(countryCode))
	if loc, ok := countryLocaleMap[cc]; ok {
		return loc
	}
	return "en_US.UTF-8"
}

// ProbeRunnerExit 通过已有 Runner 真实探测出口 IP、国家/城市、ISP 与归属时区，并复测 Keep-Alive RTT。
func ProbeRunnerExit(runner *Runner, timeout time.Duration) config.ProxyTestResult {
	res := config.ProxyTestResult{
		TestedAt: config.NowRFC3339(),
	}
	if runner == nil {
		res.Error = "proxy runner is nil"
		return res
	}
	if timeout <= 0 {
		timeout = 14 * time.Second
	}
	tr := &http.Transport{
		MaxIdleConns:        4,
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     15 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return runner.DialTCP(ctx, addr)
		},
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{
		Timeout:   timeout,
		Transport: tr,
	}

	type probeEndpoint struct {
		infoURL string
		pingURL string
	}
	endpoints := []probeEndpoint{
		{infoURL: "https://ipinfo.io/json", pingURL: "https://ipinfo.io/ip"},
		{infoURL: "http://ip-api.com/json", pingURL: "http://ip-api.com/json?fields=status"},
	}
	var lastErr error
	for _, ep := range endpoints {
		start := time.Now()
		resp, err := client.Get(ep.infoURL)
		coldElapsed := time.Since(start).Milliseconds()
		if err != nil {
			lastErr = err
			continue
		}
		body, rerr := io.ReadAll(io.LimitReader(resp.Body, 32*1024))
		_ = resp.Body.Close()
		if rerr != nil {
			lastErr = fmt.Errorf("read %s: %w", ep.infoURL, rerr)
			continue
		}
		if resp.StatusCode != 200 {
			lastErr = fmt.Errorf("http %d from %s", resp.StatusCode, ep.infoURL)
			continue
		}
		var info map[string]any
		if json.Unmarshal(body, &info) == nil {
			str := func(keys ...string) string {
				for _, k := range keys {
					if v, ok := info[k].(string); ok && v != "" {
						return v
					}
				}
				return ""
			}
			if status, ok := info["status"].(string); ok && status == "fail" {
				lastErr = fmt.Errorf("probe API failed at %s: %s", ep.infoURL, str("message"))
				continue
			}
			ip := str("ip", "query")
			if ip == "" {
				lastErr = fmt.Errorf("probe response missing egress IP from %s", ep.infoURL)
				continue
			}
			// 在已建立的 Keep-Alive 连接上复测一次轻量请求，得到真实单程 RTT（避免把双跳冷建连 5x RTT 误当成线路延迟）
			latencyMs := coldElapsed
			if ep.pingURL != "" {
				pStart := time.Now()
				if pResp, perr := client.Get(ep.pingURL); perr == nil {
					_, _ = io.Copy(io.Discard, io.LimitReader(pResp.Body, 1024))
					_ = pResp.Body.Close()
					if pResp.StatusCode == 200 {
						if warm := time.Since(pStart).Milliseconds(); warm > 0 {
							latencyMs = warm
						}
					}
				}
			}
			res.OK = true
			res.LatencyMs = latencyMs
			res.IP = ip
			res.Country = str("country", "countryCode")
			res.City = str("city", "regionName", "region")
			res.Org = str("org", "isp", "as")
			res.Timezone = str("timezone")
			return res
		}
		lastErr = fmt.Errorf("invalid JSON response from %s", ep.infoURL)
	}
	if lastErr != nil {
		res.Error = lastErr.Error()
	} else {
		res.Error = "proxy chain test failed"
	}
	return res
}
