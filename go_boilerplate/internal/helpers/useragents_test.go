package helpers

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

const (
	winBase    = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36"
	iosBase    = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) "
	androidBas = "Mozilla/5.0 (Linux; Android 13; SM-S918B) AppleWebKit/537.36 (KHTML, like Gecko) "
)

func TestUserAgentHelpers(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, ua, os, device, browser string
	}{
		{"Chrome Windows", winBase, "Windows", "desktop", "chrome"},
		{"Edge Windows", winBase + " Edg/120.0", "Windows", "desktop", "edge"},
		{"Opera Windows", winBase + " OPR/106.0", "Windows", "desktop", "opera"},
		{"Firefox Linux", "Mozilla/5.0 (X11; Linux x86_64; rv:121.0) Gecko/20100101 Firefox/121.0", "Linux", "desktop", "firefox"},
		{"Safari macOS", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Safari/605.1.15", "macOS", "desktop", "safari"},
		{"Safari iPhone", iosBase + "Version/17.0 Mobile/15E148 Safari/604.1", "iOS", "mobile", "safari"},
		{"Chrome iPhone", iosBase + "CriOS/120.0 Mobile/15E148 Safari/604.1", "iOS", "mobile", "chrome"},
		{"Firefox iPhone", iosBase + "FxiOS/121.0 Mobile/15E148 Safari/605.1.15", "iOS", "mobile", "firefox"},
		{"Safari iPad", "Mozilla/5.0 (iPad; CPU OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1", "iOS", "tablet", "safari"},
		{"Chrome Android phone", androidBas + "Chrome/120.0 Mobile Safari/537.36", "Android", "mobile", "chrome"},
		{"Chrome Android tablet", androidBas + "Chrome/120.0 Safari/537.36", "Android", "tablet", "chrome"},
		{"Samsung Internet", androidBas + "SamsungBrowser/23.0 Chrome/115.0 Mobile Safari/537.36", "Android", "mobile", "unknown"},
		{"IE 10", "Mozilla/5.0 (compatible; MSIE 10.0; Windows NT 6.1; Trident/6.0)", "Windows", "desktop", "ie"},
		{"IE 11", "Mozilla/5.0 (Windows NT 10.0; Trident/7.0; rv:11.0) like Gecko", "Windows", "desktop", "ie"},
		{"Googlebot", "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)", "", "unknown", "unknown"},
		{"curl", "curl/8.4.0", "", "unknown", "unknown"},
		{"empty", "", "", "unknown", "unknown"},
		{"garbage", "\x00<script>", "", "unknown", "unknown"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.os, GetUaOS(tt.ua), "OS")
			assert.Equal(t, tt.device, GetUaDeviceType(tt.ua), "device")
			assert.Equal(t, tt.browser, GetUaBrowser(tt.ua), "browser")
		})
	}
}

// The header is client-controlled, so no input may panic.
func FuzzUserAgentHelpers(f *testing.F) {
	f.Add("")
	f.Add(winBase)
	f.Fuzz(func(t *testing.T, ua string) {
		GetUaOS(ua)
		assert.Contains(t, []string{"mobile", "tablet", "desktop", "unknown"}, GetUaDeviceType(ua))
		assert.Contains(t, []string{"chrome", "firefox", "safari", "edge", "ie", "opera", "unknown"}, GetUaBrowser(ua))
	})
}
