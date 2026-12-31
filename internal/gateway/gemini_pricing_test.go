package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

const geminiHTMLFixture = "## Gemini Helium {#gemini-helium}\n*[`gemini-helium`](/docs/models/gemini-helium)*\n" + `
Standard

<table>
<thead><tr><th>Feature</th><th>Free Tier</th><th>Paid Tier, per 1M tokens in USD</th></tr></thead>
<tbody>
<tr><th>Input price</th><th>Free of charge</th><th>

$1.50

</th></tr>
<tr><td>Output price (including thinking tokens)</td><td>Free of charge</td><td>$7.50</td></tr>
<tr><td>Context caching price</td><td>Free of charge</td><td>
$0.075
Implicit caching only (explicit caching is not supported).
</td></tr>
</tbody>
</table>
`

func TestGeminiStandardHTMLPricing(t *testing.T) {
	_, table, _ := strings.Cut(geminiHTMLFixture, "\nStandard\n")
	source := geminiHTMLFixture + "\nBatch\n" + strings.ReplaceAll(table, "$1.50", "$0.75")
	prices, err := parseGeminiPricing(strings.ReplaceAll(source, "\n", "\r\n"), time.Now())
	if err != nil || len(prices) != 2 {
		t.Fatal(prices, err)
	}
	want := map[string]bool{"gemini-helium": true, "gemini-4-helium": true}
	for _, p := range prices {
		if !want[p.Model] || p.Input == nil || *p.Input != "1.50" || p.Output == nil || *p.Output != "7.50" || p.Cached == nil || *p.Cached != "0.075" {
			t.Fatalf("wrong Standard rate: %+v", p)
		}
		delete(want, p.Model)
	}
}

func TestGeminiHTMLRejectsUnsupportedPricing(t *testing.T) {
	for _, change := range [][2]string{
		{"Standard", "Batch"}, {"Standard", "Flex"}, {"Standard", "Priority"}, {"Standard", "Contributor"},
		{"per 1M tokens", "per request"}, {"$1.50", "$1.50 per minute"},
		{"$7.50", "Not available"}, {"</table>", ""},
	} {
		source := strings.Replace(geminiHTMLFixture, change[0], change[1], 1)
		if _, err := parseGeminiPricing(source, time.Now()); err == nil || err.Error() != "pricing_format_changed" {
			t.Fatalf("unexpected result for %q: %v", change, err)
		}
	}
	if _, err := parseGeminiPricing(geminiHTMLFixture+strings.Replace(geminiHTMLFixture, "$1.50", "$2", 1), time.Now()); err == nil || err.Error() != "pricing_conflict" {
		t.Fatalf("conflicting model rates accepted: %v", err)
	}
}

func TestGeminiExplicitHeliumPriceTakesPrecedence(t *testing.T) {
	legacy := strings.NewReplacer("gemini-helium", "gemini-4-helium", "$1.50", "$2.00").Replace(geminiHTMLFixture)
	prices, err := parseGeminiPricing(geminiHTMLFixture+legacy, time.Now())
	if err != nil || len(prices) != 2 || prices[1].Model != "gemini-4-helium" || *prices[1].Input != "2.00" {
		t.Fatalf("dedicated price not respected: %+v, %v", prices, err)
	}
}

func TestGeminiHTMLContextPricing(t *testing.T) {
	source := strings.NewReplacer(
		"gemini-helium", "gemini-3.1-pro-preview",
		"$1.50", "$2, prompts &lt;= 200k tokens<br>$4, prompts > 200k tokens",
		"$7.50", "$12, prompts <= 200k tokens\n$18, prompts > 200k",
		"$0.075", "$0.20, prompts <= 200k tokens\n$0.40, prompts > 200k\n$4.50 per hour (storage price)",
	).Replace(geminiHTMLFixture)
	prices, err := parseGeminiPricing(source, time.Now())
	if err != nil || len(prices) != 1 {
		t.Fatal(prices, err)
	}
	p := prices[0]
	if p.LongPolicy != "tiered" || p.Threshold == nil || *p.Threshold != 200000 || *p.Input != "2" || *p.LongInput != "4" ||
		*p.Output != "12" || *p.LongOutput != "18" || *p.Cached != "0.20" || *p.LongCached != "0.40" {
		t.Fatal("incorrect context pricing", p)
	}
	if _, err := parseGeminiPricing(strings.Replace(source, "> 200k", "> 100k", 1), time.Now()); err == nil {
		t.Fatal("accepted overlapping context tiers")
	}
}

func TestLiveGeminiPricingSnapshot(t *testing.T) {
	path := os.Getenv("TEST_GEMINI_PRICING_SNAPSHOT")
	if path == "" {
		t.Skip("optional downloaded Gemini pricing snapshot")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	prices, err := parseGeminiPricing(string(data), time.Now())
	if err != nil || len(prices) < 10 {
		t.Fatalf("parsed %d models, err=%v", len(prices), err)
	}
	t.Logf("parsed %d Gemini Standard model IDs", len(prices))
	t.Run("sync", func(t *testing.T) {
		a, _ := testApp(t)
		source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(data)
		}))
		defer source.Close()
		ctx := context.Background()
		n, err := a.syncPricing(ctx, "gemini", source.URL)
		if err != nil || n != len(prices) {
			t.Fatalf("synced %d prices: %v", n, err)
		}
		var ready int
		if err := a.DB.QueryRow(ctx, "SELECT count(*) FROM ("+pricingRows+") p WHERE platform='gemini' AND price_status='ready'").Scan(&ready); err != nil || ready != n {
			t.Fatalf("expected %d ready prices, got %d: %v", n, ready, err)
		}
	})
}

func TestGeminiFlashPricingWithCacheStorage(t *testing.T) {
	markdown := "\n## Flash\n*[`gemini-3.8-flash`](/docs/models/gemini-3.8-flash)*\n\n  {% tab title=\"Standard\" %}\n  {% table %}\n  * Feature\n  * Free Tier\n  * Paid Tier, per 1M tokens in USD\n\n  ---\n\n  * Input price\n  * Free of charge\n  * $0.75 through December 31, 2026.   \n  $1.50 starting January 1, 2027.\n\n  ---\n\n  * Output price (including thinking tokens)\n  * Free of charge\n  * $3.75 through December 31, 2026.   \n  $7.50 starting January 1, 2027.\n\n  ---\n\n  * Context caching price\n  * Free of charge\n  * $0.075 through December 31, 2026.   \n  $0.15 starting January 1, 2027.   \n  $0.50 / 1,000,000 tokens per hour (storage price) through December 31, 2026.   \n  $1.00 / 1,000,000 tokens per hour (storage price) starting January 1, 2027.\n  {% /table %}\n  {% /tab %}\n"
	for _, tc := range []struct {
		now                   time.Time
		input, output, cached string
	}{
		{time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC), "0.75", "3.75", "0.075"},
		{time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), "1.50", "7.50", "0.15"},
	} {
		prices, err := parseGeminiPricing(markdown, tc.now)
		if err != nil || len(prices) != 1 {
			t.Fatalf("parse prices: got %d rows, err=%v", len(prices), err)
		}
		p := prices[0]
		if p.Model != "gemini-3.8-flash" || p.Input == nil || p.Output == nil || p.Cached == nil || *p.Input != tc.input || *p.Output != tc.output || *p.Cached != tc.cached {
			t.Fatalf("unexpected price for %s: %+v", tc.now, p)
		}
	}
}
